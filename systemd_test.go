package servicekit_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	servicekit "github.com/lowaa/go-service-kit"
)

const (
	lingerCmd  = "loginctl show-user 1000 -p Linger"
	showEnvCmd = "systemctl --user show-environment"
)

func TestSystemdInstallWritesTheUnitAndRestartsIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Linux, notes)
	f.runner.Answer(lingerCmd, &servicekit.Result{Stdout: "Linger=no\n"})
	res, err := f.mgr.Install(t.Context())
	require.NoError(t, err)
	want := filepath.Join(f.home, ".config", "systemd", "user", "acme-notes.service")
	assert.Equal(t, &servicekit.Installed{UnitPath: want, Linger: servicekit.LingerOff}, res)
	info, err := os.Stat(want)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	assert.Equal(t, []string{
		showEnvCmd,
		"systemctl --user daemon-reload",
		"systemctl --user enable acme-notes.service",
		"systemctl --user restart acme-notes.service",
		lingerCmd,
	}, f.runner.Calls())
	assert.Equal(t, "/run/user/1000/acme-notes", f.mgr.RuntimeDir())
	assert.Equal(t, "journalctl --user -u acme-notes.service", f.mgr.Logs())
	entries, err := os.ReadDir(filepath.Dir(want))
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file is left")
}

func TestSystemdRuntimeDirIsUnderTheHostsRuntimeRoot(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Linux, notes)
	f.host.RuntimeRoot = "/srv/run"
	f.remake(t)
	assert.Equal(t, "/srv/run/1000/acme-notes", f.mgr.RuntimeDir())
}

func TestAFailedWriteLeavesNoTemporaryFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Linux, notes)
	// A directory in the unit's place, which the rename can't replace.
	require.NoError(t, os.MkdirAll(f.mgr.UnitPath(), 0o700))
	_, err := f.mgr.Install(t.Context())
	require.ErrorContains(t, err, "writing "+f.mgr.UnitPath())
	entries, err := os.ReadDir(filepath.Dir(f.mgr.UnitPath()))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, filepath.Base(f.mgr.UnitPath()), entries[0].Name())
}

func TestSystemdInstallStopsAtAFailingCommand(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Linux, notes)
	f.runner.Answer("systemctl --user daemon-reload", &servicekit.Result{ExitCode: 1, Stderr: "No medium found\n"})
	_, err := f.mgr.Install(t.Context())
	require.ErrorContains(t, err, "No medium found")
	assert.Equal(t, []string{showEnvCmd, "systemctl --user daemon-reload"}, f.runner.Calls())
}

func TestSystemdPreflight(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Linux, notes)
	require.NoError(t, f.mgr.Preflight(t.Context()))
	assert.Equal(t, []string{showEnvCmd}, f.runner.Calls(), "it changes nothing")
	f.runner.Answer(showEnvCmd, &servicekit.Result{ExitCode: 1, Stderr: "Failed to connect to bus"})
	err := f.mgr.Preflight(t.Context())
	require.ErrorIs(t, err, servicekit.ErrNoServiceManager)
	assert.ErrorContains(t, err, "Failed to connect to bus")
}

// The unit must go where the user manager looks, which its own
// XDG_CONFIG_HOME decides.
func TestSystemdInstallNeedsTheManagersConfigHome(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, ours, managers string
		ok                   bool
	}{
		{"both default", "", "", true},
		{"both the same", "/c", "XDG_CONFIG_HOME=/c/\n", true},
		{"quoted by systemctl", `/a b\'`, `XDG_CONFIG_HOME=$'/a b\\\''` + "\n", true},
		{"only the shell's", "/c", "HOME=/h\n", false},
		{"only the manager's", "", "XDG_CONFIG_HOME=/c\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, servicekit.Linux, notes)
			f.host.ConfigHome = tc.ours
			f.remake(t)
			f.runner.Answer(showEnvCmd, &servicekit.Result{Stdout: "LANG=C\n" + tc.managers})
			err := f.mgr.Preflight(t.Context())
			if tc.ok {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "import-environment")
			require.NotErrorIs(t, err, servicekit.ErrNoServiceManager, "the manager answered")
			f.runner.Reset()
			_, err = f.mgr.Install(t.Context())
			require.Error(t, err)
			assert.NoFileExists(t, f.mgr.UnitPath())
			assert.Equal(t, []string{showEnvCmd}, f.runner.Calls())
		})
	}
}

func TestCommandsNeedAnInstalledService(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{servicekit.Linux, servicekit.Darwin} {
		f := newFixture(t, goos, notes)
		for name, op := range map[string]func(context.Context) error{
			"uninstall": f.mgr.Uninstall, "start": f.mgr.Start, "stop": f.mgr.Stop, "restart": f.mgr.Restart,
		} {
			assert.ErrorIs(t, op(t.Context()), servicekit.ErrNotInstalled, name)
		}
		assert.Empty(t, f.runner.Calls())
	}
}

func TestSystemdLifecycle(t *testing.T) {
	t.Parallel()
	f := newInstalled(t, servicekit.Linux, notes)
	require.NoError(t, f.mgr.Stop(t.Context()))
	require.NoError(t, f.mgr.Start(t.Context()))
	require.NoError(t, f.mgr.Restart(t.Context()))
	require.NoError(t, f.mgr.Uninstall(t.Context()))
	assert.Equal(t, []string{
		"systemctl --user stop acme-notes.service",
		"systemctl --user start acme-notes.service",
		"systemctl --user restart acme-notes.service",
		"systemctl --user disable --now acme-notes.service",
		"systemctl --user daemon-reload",
	}, f.runner.Calls())
	assert.NoFileExists(t, f.mgr.UnitPath())
}

func TestSystemdUninstallKeepsTheUnitOfAServiceItCouldNotStop(t *testing.T) {
	t.Parallel()
	f := newInstalled(t, servicekit.Linux, notes)
	f.runner.Answer("systemctl --user disable --now acme-notes.service", &servicekit.Result{ExitCode: 1, Stderr: "Job failed"})
	require.ErrorContains(t, f.mgr.Uninstall(t.Context()), "Job failed")
	assert.FileExists(t, f.mgr.UnitPath())
}

func TestSystemdUninstallReportsAFailedReload(t *testing.T) {
	t.Parallel()
	f := newInstalled(t, servicekit.Linux, notes)
	f.runner.Answer("systemctl --user daemon-reload", &servicekit.Result{ExitCode: 1, Stderr: "No medium found"})
	require.ErrorContains(t, f.mgr.Uninstall(t.Context()), "No medium found")
	assert.NoFileExists(t, f.mgr.UnitPath())
}

func TestSystemdStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                    string
		active, enabled, linger servicekit.Result
		want                    servicekit.Status
	}{
		{
			"running", servicekit.Result{Stdout: "active\n"}, servicekit.Result{Stdout: "enabled\n"},
			servicekit.Result{Stdout: "Linger=yes\n"},
			servicekit.Status{Installed: true, Enabled: true, Running: true, State: "active", Linger: servicekit.LingerOn},
		},
		{
			"failed and disabled", servicekit.Result{Stdout: "failed\n", ExitCode: 3},
			servicekit.Result{Stdout: "disabled\n", ExitCode: 1}, servicekit.Result{ExitCode: 1, Stderr: "no such user"},
			servicekit.Status{Installed: true, State: "failed", Linger: servicekit.LingerUnknown},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newInstalled(t, servicekit.Linux, notes)
			f.runner.Answer("systemctl --user is-active acme-notes.service", &tc.active)
			f.runner.Answer("systemctl --user is-enabled acme-notes.service", &tc.enabled)
			f.runner.Answer(lingerCmd, &tc.linger)
			got, err := f.mgr.Status(t.Context())
			require.NoError(t, err)
			tc.want.UnitPath = f.mgr.UnitPath()
			assert.Equal(t, &tc.want, got)
		})
	}
}

func TestSystemdStatusOfAServiceNotInstalled(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Linux, notes)
	f.runner.Answer(lingerCmd, &servicekit.Result{Stdout: "?"})
	st, err := f.mgr.Status(t.Context())
	require.NoError(t, err)
	assert.Equal(t, &servicekit.Status{UnitPath: f.mgr.UnitPath(), State: "not installed", Linger: servicekit.LingerUnknown}, st)
	assert.Equal(t, []string{lingerCmd}, f.runner.Calls())
}

func TestSystemdStatusReportsSystemctlItselfFailing(t *testing.T) {
	t.Parallel()
	for _, verb := range []string{"is-active", "is-enabled"} {
		f := newInstalled(t, servicekit.Linux, notes)
		cmd := "systemctl --user " + verb + " acme-notes.service"
		f.runner.Answer(cmd, &servicekit.Result{ExitCode: 1, Stderr: "Failed to connect to bus"})
		_, err := f.mgr.Status(t.Context())
		require.ErrorContains(t, err, "Failed to connect to bus")
		f.runner.Fail(cmd, errors.New("systemctl: not found"))
		_, err = f.mgr.Status(t.Context())
		require.ErrorContains(t, err, "not found")
	}
}

func TestUnescape(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		``: ``, `a b`: `a b`, `a\"b`: `a"b`, `\\`: `\`, `\\\"`: `\"`, `\\n`: `\n`, `a\`: `a\`, `é\é`: `éé`,
	} {
		assert.Equal(t, want, servicekit.Unescape(in), in)
	}
}
