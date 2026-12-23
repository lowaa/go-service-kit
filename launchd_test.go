package servicekit_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	servicekit "github.com/lowaa/go-service-kit"
)

const (
	job         = "gui/1000/com.example.acme-notes"
	domainCmd   = "launchctl print gui/1000"
	printCmd    = "launchctl print " + job
	disabledCmd = "launchctl print-disabled gui/1000"
)

var (
	notLoaded = &servicekit.Result{ExitCode: 113, Stderr: "Could not find service"}
	running   = &servicekit.Result{Stdout: job + " = {\n\tactive count = 1\n\tstate = running\n\tendpoints = {\n\t\tstate = off\n\t}\n}\n"}
)

func TestLaunchdInstall(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		printed *servicekit.Result
		bootout []string
	}{
		{"first", notLoaded, nil},
		{"again boots the old job out", running, []string{"launchctl bootout " + job}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, servicekit.Darwin, notes)
			f.runner.Answer(printCmd, tc.printed)
			res, err := f.mgr.Install(t.Context())
			require.NoError(t, err)
			want := filepath.Join(f.home, "Library", "LaunchAgents", "com.example.acme-notes.plist")
			assert.Equal(t, &servicekit.Installed{UnitPath: want, Linger: servicekit.LingerNotApplicable}, res)
			assert.FileExists(t, want)
			assert.DirExists(t, filepath.Dir(f.svc.Launchd.LogFile), "launchd won't create it")
			calls := append([]string{domainCmd, printCmd}, tc.bootout...)
			assert.Equal(t, append(calls, "launchctl enable "+job, "launchctl bootstrap gui/1000 "+want), f.runner.Calls())
			assert.Equal(t, f.svc.Launchd.LogFile, f.mgr.Logs())
			assert.Empty(t, f.mgr.RuntimeDir())
		})
	}
}

func TestLaunchdInstallStopsAtAFailingCommand(t *testing.T) {
	t.Parallel()
	for _, cmd := range []string{printCmd, "launchctl bootout " + job, "launchctl enable " + job, "launchctl bootstrap gui/1000 PLIST"} {
		f := newFixture(t, servicekit.Darwin, notes)
		cmd = withPlist(cmd, f)
		f.runner.Answer(cmd, &servicekit.Result{ExitCode: 5, Stderr: "Input/output error"})
		_, err := f.mgr.Install(t.Context())
		require.ErrorContains(t, err, "Input/output error")
		calls := f.runner.Calls()
		assert.Equal(t, cmd, calls[len(calls)-1])
	}
}

func TestLaunchdInstallNeedsAGUILogin(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Darwin, notes)
	f.runner.Answer(domainCmd, &servicekit.Result{ExitCode: 113, Stderr: "Could not find domain"})
	_, err := f.mgr.Install(t.Context())
	require.ErrorIs(t, err, servicekit.ErrNoServiceManager)
	require.ErrorContains(t, err, "logged in at the Mac")
	assert.NoFileExists(t, f.mgr.UnitPath())
}

func TestLaunchdLifecycle(t *testing.T) {
	t.Parallel()
	bootstrap := []string{printCmd, "launchctl bootstrap gui/1000 PLIST"}
	for _, tc := range []struct {
		name                 string
		printed              *servicekit.Result
		start, restart, stop []string
	}{
		{
			"loaded", running,
			[]string{printCmd, "launchctl kickstart " + job},
			[]string{printCmd, "launchctl kickstart -k " + job},
			[]string{printCmd, "launchctl bootout " + job},
		},
		{"not loaded", notLoaded, bootstrap, bootstrap, []string{printCmd}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newInstalled(t, servicekit.Darwin, notes)
			f.runner.Answer(printCmd, tc.printed)
			for _, op := range []struct {
				run  func(context.Context) error
				want []string
			}{{f.mgr.Start, tc.start}, {f.mgr.Restart, tc.restart}, {f.mgr.Stop, tc.stop}, {f.mgr.Uninstall, tc.stop}} {
				assert.FileExists(t, f.mgr.UnitPath())
				f.runner.Reset()
				require.NoError(t, op.run(t.Context()))
				want := make([]string, len(op.want))
				for i, c := range op.want {
					want[i] = withPlist(c, f)
				}
				assert.Equal(t, want, f.runner.Calls())
			}
			assert.NoFileExists(t, f.mgr.UnitPath())
		})
	}
}

func TestLaunchdAFailedPrintIsNotNotLoaded(t *testing.T) {
	t.Parallel()
	f := newInstalled(t, servicekit.Darwin, notes)
	f.runner.Answer(printCmd, &servicekit.Result{ExitCode: 1, Stderr: "launchd is unwell"})
	for _, op := range []func(context.Context) error{f.mgr.Stop, f.mgr.Uninstall, f.mgr.Start} {
		require.ErrorContains(t, op(t.Context()), "unwell")
	}
	_, err := f.mgr.Status(t.Context())
	require.ErrorContains(t, err, "unwell")
	assert.FileExists(t, f.mgr.UnitPath(), "a job that may still run keeps its plist")
}

func TestLaunchdStatus(t *testing.T) {
	t.Parallel()
	const label = "\t\"com.example.acme-notes\" => "
	for _, tc := range []struct {
		name     string
		install  bool
		printed  *servicekit.Result
		disabled string
		want     servicekit.Status
	}{
		{"running", true, running, "\t\"com.example.acme-notes2\" => disabled\n", servicekit.Status{Installed: true, Enabled: true, Running: true, State: "running"}},
		{"enabled by name", true, running, label + "enabled\n", servicekit.Status{Installed: true, Enabled: true, Running: true, State: "running"}},
		{"disabled", true, notLoaded, label + "disabled\n", servicekit.Status{Installed: true, State: "not loaded"}},
		{"disabled on older macOS", true, notLoaded, label + "true\n", servicekit.Status{Installed: true, State: "not loaded"}},
		{"exited", true, &servicekit.Result{Stdout: "x = {\n\tstate = not running\n}\n"}, "", servicekit.Status{Installed: true, Enabled: true, State: "not running"}},
		{"no state line", true, &servicekit.Result{Stdout: "x = {\n\t\tstate = running\n}\n"}, "", servicekit.Status{Installed: true, Enabled: true, State: "loaded"}},
		{"not installed", false, notLoaded, "", servicekit.Status{State: "not loaded"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, servicekit.Darwin, notes)
			if tc.install {
				_, err := f.mgr.Install(t.Context())
				require.NoError(t, err)
			}
			f.runner.Answer(printCmd, tc.printed)
			f.runner.Answer(disabledCmd, &servicekit.Result{Stdout: "disabled services = {\n" + tc.disabled + "}\n"})
			got, err := f.mgr.Status(t.Context())
			require.NoError(t, err)
			tc.want.UnitPath, tc.want.Linger = f.mgr.UnitPath(), servicekit.LingerNotApplicable
			assert.Equal(t, &tc.want, got)
		})
	}
}

func TestLaunchdStatusReportsAFailingDisabledList(t *testing.T) {
	t.Parallel()
	f := newInstalled(t, servicekit.Darwin, notes)
	f.runner.Answer(disabledCmd, &servicekit.Result{ExitCode: 1, Stderr: "unwell"})
	_, err := f.mgr.Status(t.Context())
	require.ErrorContains(t, err, "unwell")
}

// withPlist puts the fixture's plist path in an expected command.
func withPlist(cmd string, f *fixture) string {
	if cmd == "launchctl bootstrap gui/1000 PLIST" {
		return "launchctl bootstrap gui/1000 " + f.mgr.UnitPath()
	}
	return cmd
}
