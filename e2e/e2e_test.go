// Package e2e drives servicekit against a real systemd user manager. run.sh
// runs it in a container, the only place it doesn't skip.
package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	servicekit "github.com/lowaa/go-service-kit"
)

// bound is far longer than anything here takes: it ends a wait for something
// that will never come.
const bound = 20 * time.Second

// report is app's Report.
type report struct {
	PID        int
	Executable string
	Args       []string
	Env        []string
	Dir        string
	Status     string
}

// rig is one installed app and the FIFO its starts arrive on.
type rig struct {
	svc  *servicekit.Service
	mgr  servicekit.Manager
	fifo *os.File
	in   *bufio.Reader
}

// newRig makes a service of the app, changed by change, and removes it at the
// end. dir is where it lives under the home.
func newRig(t *testing.T, name, dir string, change func(*servicekit.Service)) *rig {
	t.Helper()
	if os.Getenv("SERVICEKIT_E2E") == "" {
		t.Skip("needs run.sh's container")
	}
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	root := filepath.Join(home, dir)
	require.NoError(t, os.MkdirAll(root, 0o700))
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	bin := filepath.Join(root, name)
	require.NoError(t, os.Symlink("/e2e/app", bin))
	fifo := filepath.Join(root, "starts")
	require.NoError(t, syscall.Mkfifo(fifo, 0o600))
	r := &rig{}
	// Read-write, so the FIFO never ends between two starts.
	r.fifo, err = os.OpenFile(fifo, os.O_RDWR, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.fifo.Close() })
	r.in = bufio.NewReader(r.fifo)
	r.svc = &servicekit.Service{
		Name: name, Binary: bin, WorkingDir: root,
		Env:         []servicekit.EnvVar{{Name: "E2E_REPORT", Value: fifo}},
		StopTimeout: 10 * time.Second,
		Restart:     servicekit.RestartPolicy{Delay: 10 * time.Millisecond},
	}
	if change != nil {
		change(r.svc)
	}
	r.mgr, err = servicekit.New(r.svc, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		if _, err := os.Stat(r.mgr.UnitPath()); err == nil {
			// Not t.Context(), which has ended by now.
			assert.NoError(t, r.mgr.Uninstall(context.Background()))
		}
	})
	return r
}

// started waits for the app's next start.
func (r *rig) started(t *testing.T) *report {
	t.Helper()
	require.NoError(t, r.fifo.SetReadDeadline(time.Now().Add(bound)))
	line, err := r.in.ReadBytes('\n')
	require.NoError(t, err, "the app didn't start")
	var rep report
	require.NoError(t, json.Unmarshal(line, &rep))
	return &rep
}

func (r *rig) status(t *testing.T) *servicekit.Status {
	t.Helper()
	st, err := r.mgr.Status(t.Context())
	require.NoError(t, err)
	return st
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestLifecycle(t *testing.T) {
	r := newRig(t, "acme-notes", "notes", nil)
	ctx := t.Context()
	require.NoError(t, r.mgr.Preflight(ctx))
	assert.Equal(t, "not installed", r.status(t).State)

	res, err := r.mgr.Install(ctx)
	require.NoError(t, err)
	assert.Equal(t, servicekit.LingerOn, res.Linger)
	first := r.started(t)
	want := &servicekit.Status{
		UnitPath: res.UnitPath, Installed: true, Enabled: true, Running: true, State: "active", Linger: servicekit.LingerOn,
	}
	assert.Equal(t, want, r.status(t))
	assert.Equal(t, r.svc.Binary, first.Executable, "the symlink, not what it points to")

	require.NoError(t, r.mgr.Restart(ctx))
	second := r.started(t)
	assert.NotEqual(t, first.PID, second.PID)
	assert.False(t, alive(first.PID))

	// A reinstall takes up what changed.
	r.svc.Args = []string{"changed"}
	r.mgr, err = servicekit.New(r.svc, nil)
	require.NoError(t, err)
	_, err = r.mgr.Install(ctx)
	require.NoError(t, err)
	third := r.started(t)
	assert.Equal(t, []string{"changed"}, third.Args)
	assert.False(t, alive(second.PID))

	require.NoError(t, r.mgr.Stop(ctx))
	assert.False(t, alive(third.PID))
	st := r.status(t)
	assert.False(t, st.Running)
	assert.True(t, st.Enabled, "it starts again at boot")
	require.NoError(t, r.mgr.Start(ctx))
	fourth := r.started(t)

	require.NoError(t, r.mgr.Uninstall(ctx))
	assert.False(t, alive(fourth.PID))
	assert.NoFileExists(t, res.UnitPath)
	assert.NoFileExists(t, filepath.Join(filepath.Dir(res.UnitPath), "default.target.wants", "acme-notes.service"))
	assert.FileExists(t, r.svc.Binary, "only the unit goes")
	assert.ErrorIs(t, r.mgr.Start(ctx), servicekit.ErrNotInstalled)
}

func TestCrashRestart(t *testing.T) {
	r := newRig(t, "acme-crash", "crash", nil)
	_, err := r.mgr.Install(t.Context())
	require.NoError(t, err)
	first := r.started(t)
	require.NoError(t, syscall.Kill(first.PID, syscall.SIGKILL))
	second := r.started(t)
	assert.NotEqual(t, first.PID, second.PID)
	assert.True(t, r.status(t).Running)
}

// systemd's own limit is 5 starts in 10s. Past it a service that can't start
// yet stays down, unless the policy says to keep trying.
func TestStartLimit(t *testing.T) {
	crash := func(s *servicekit.Service) {
		s.Env = append(s.Env, servicekit.EnvVar{Name: "E2E_MODE", Value: "crash"})
	}
	t.Run("none", func(t *testing.T) {
		r := newRig(t, "acme-patient", "patient", func(s *servicekit.Service) {
			crash(s)
			s.Restart.NoStartLimit = true
		})
		_, err := r.mgr.Install(t.Context())
		require.NoError(t, err)
		for range 12 {
			r.started(t)
		}
	})
	t.Run("systemd's", func(t *testing.T) {
		r := newRig(t, "acme-limited", "limited", crash)
		_, err := r.mgr.Install(t.Context())
		require.NoError(t, err)
		for range 5 {
			r.started(t)
		}
		require.Eventually(t, func() bool { return r.status(t).State == "failed" }, bound, 50*time.Millisecond)
	})
}

// Everything that needs escaping reaches the process as the app gave it, and
// systemd accepts the further settings.
func TestTheProcessGetsWhatTheAppGave(t *testing.T) {
	const value = `x=%h $HOME ${HOME} "q" 'r' \s <&> é\`
	args := []string{"", `$HOME ${HOME} %h`, `a "b" 'c' \d`, ";", "--flag=<&>"}
	r := newRig(t, "acme-awkward", `a b%h$x&<>`, func(s *servicekit.Service) {
		s.Description = `100% "notes" \o/`
		s.Args = args
		// The binary's path can't have these, but a directory's can.
		s.WorkingDir = filepath.Join(s.WorkingDir, `w\d "q" 'r'`)
		require.NoError(t, os.Mkdir(s.WorkingDir, 0o700))
		s.Env = append(s.Env, servicekit.EnvVar{Name: "AWKWARD", Value: value})
		s.Systemd.RuntimeDirectory = "acme-awkward"
		s.Systemd.PreserveRuntimeDirectory = true
		s.Systemd.Settings = []servicekit.Setting{{Name: "NoNewPrivileges", Value: "yes"}, {Name: "UMask", Value: "0027"}}
	})
	_, err := r.mgr.Install(t.Context())
	require.NoError(t, err)
	got := r.started(t)
	assert.Equal(t, r.svc.Binary, got.Executable)
	assert.Equal(t, args, got.Args)
	assert.Contains(t, got.Env, "AWKWARD="+value)
	assert.Equal(t, r.svc.WorkingDir, got.Dir)
	assert.Contains(t, got.Status, "NoNewPrivs:\t1")
	assert.Contains(t, got.Status, "Umask:\t0027")

	bin, err := r.mgr.InstalledBinary()
	require.NoError(t, err)
	assert.Equal(t, r.svc.Binary, bin)
	env, err := r.mgr.InstalledEnv()
	require.NoError(t, err)
	assert.Equal(t, value, env["AWKWARD"])

	require.NoError(t, r.mgr.Stop(t.Context()))
	info, err := os.Stat(r.mgr.RuntimeDir())
	require.NoError(t, err, "made by systemd, and kept")
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
}

func TestStopKillsAtTheTimeout(t *testing.T) {
	r := newRig(t, "acme-stubborn", "stubborn", func(s *servicekit.Service) {
		s.StopTimeout = time.Second
		s.Env = append(s.Env, servicekit.EnvVar{Name: "E2E_MODE", Value: "stubborn"})
	})
	_, err := r.mgr.Install(t.Context())
	require.NoError(t, err)
	pid := r.started(t).PID
	require.NoError(t, r.mgr.Stop(t.Context()))
	assert.False(t, alive(pid))
}

// The user manager reads units under its own XDG_CONFIG_HOME, which it
// reports quoted when it has a space.
func TestPreflightComparesTheConfigHome(t *testing.T) {
	r := newRig(t, "acme-config", "config", nil)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(r.svc.WorkingDir, "my config"))
	m, err := servicekit.New(r.svc, nil)
	require.NoError(t, err)
	require.ErrorContains(t, m.Preflight(t.Context()), "import-environment")

	run := servicekit.Exec{}
	res, err := run.Run(t.Context(), "systemctl", "--user", "import-environment", "XDG_CONFIG_HOME")
	require.NoError(t, err)
	require.Zero(t, res.ExitCode, res.Stderr)
	defer func() { _, _ = run.Run(t.Context(), "systemctl", "--user", "unset-environment", "XDG_CONFIG_HOME") }()
	require.NoError(t, m.Preflight(t.Context()))

	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	require.ErrorIs(t, m.Preflight(t.Context()), servicekit.ErrNoServiceManager)
}
