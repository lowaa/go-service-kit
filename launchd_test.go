package servicekit_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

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
	ioError   = &servicekit.Result{ExitCode: 5, Stderr: "Input/output error"}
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
		{"again boots the old job out", running, []string{"launchctl bootout " + job, printCmd}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, servicekit.Darwin, notes)
			f.runner.AnswerSequence(printCmd, tc.printed, notLoaded)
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
	for _, tc := range []struct {
		cmd string
		// leftOff is whether the old job had gone by then.
		leftOff bool
	}{
		{printCmd, false},
		{"launchctl bootout " + job, false},
		{"launchctl enable " + job, true},
		{"launchctl bootstrap gui/1000 PLIST", true},
	} {
		f := newFixture(t, servicekit.Darwin, notes)
		cmd := withPlist(tc.cmd, f)
		f.runner.Answer(cmd, ioError)
		_, err := f.mgr.Install(t.Context())
		require.ErrorContains(t, err, "Input/output error")
		calls := f.runner.Calls()
		assert.Equal(t, cmd, calls[len(calls)-1])
		if tc.leftOff {
			assert.ErrorContains(t, err, "not running; start it with `"+withPlist("launchctl bootstrap gui/1000 PLIST", f)+"`", cmd)
		} else {
			assert.NotContains(t, err.Error(), "not running", cmd)
		}
	}
}

// The old job's process outlives `launchctl bootout`, and launchd won't
// take the new plist until it has gone.
func TestLaunchdInstallWaitsForTheOldJobToGo(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		bootout *servicekit.Result
		looks   int
	}{
		{"gone at once", &servicekit.Result{}, 0},
		{"gone after a few looks", &servicekit.Result{}, 3},
		{"bootout still in progress", &servicekit.Result{ExitCode: 36, Stderr: "Boot-out failed: 36: Operation now in progress"}, 2},
		{"gone before the bootout", &servicekit.Result{ExitCode: 3, Stderr: "Boot-out failed: 3: No such process"}, 0},
		{"not found by the bootout", notLoaded, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, servicekit.Darwin, notes)
			f.runner.Answer("launchctl bootout "+job, tc.bootout)
			printed := []*servicekit.Result{running}
			for range tc.looks {
				printed = append(printed, running)
			}
			f.runner.AnswerSequence(printCmd, append(printed, notLoaded)...)
			_, err := f.mgr.Install(t.Context())
			require.NoError(t, err)
			waits := make([]string, tc.looks+1)
			for i := range waits {
				waits[i] = printCmd
			}
			want := append(append([]string{domainCmd, printCmd, "launchctl bootout " + job}, waits...),
				"launchctl enable "+job, withPlist("launchctl bootstrap gui/1000 PLIST", f))
			assert.Equal(t, want, f.runner.Calls())
			assert.Equal(t, time.Duration(tc.looks)*servicekit.LaunchdPoll, f.clock.Elapsed())
		})
	}
}

func TestLaunchdInstallGivesUpOnAJobThatNeverGoes(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Darwin, notes)
	f.runner.Answer(printCmd, running)
	_, err := f.mgr.Install(t.Context())
	require.ErrorContains(t, err, "launchd still has "+job+" 1m35s after its bootout")
	require.ErrorContains(t, err, "the service is not running; start it with `"+withPlist("launchctl bootstrap gui/1000 PLIST", f)+"`")
	assert.NotContains(t, f.runner.Calls(), "launchctl enable "+job)
	// The stop timeout (65s) and the commands' margin (30s), and no more.
	budget := 95 * time.Second
	assert.GreaterOrEqual(t, f.clock.Elapsed(), budget)
	assert.Less(t, f.clock.Elapsed(), budget+servicekit.LaunchdPoll)
}

func TestLaunchdStopWaitsForTheJobToGo(t *testing.T) {
	t.Parallel()
	f := newInstalled(t, servicekit.Darwin, notes)
	f.runner.AnswerSequence(printCmd, running, running, notLoaded)
	require.NoError(t, f.mgr.Stop(t.Context()))
	assert.Equal(t, []string{printCmd, "launchctl bootout " + job, printCmd, printCmd}, f.runner.Calls())

	f.runner.Answer(printCmd, running)
	for _, op := range []func(context.Context) error{f.mgr.Stop, f.mgr.Uninstall} {
		err := op(t.Context())
		require.ErrorContains(t, err, "after its bootout")
		assert.NotContains(t, err.Error(), "start it with", "a stop leaves it off on purpose")
	}
	assert.FileExists(t, f.mgr.UnitPath(), "a job that may still run keeps its plist")
}

func TestLaunchdInstallRetriesABootstrapAfterTheBootout(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Darwin, notes)
	bootstrap := withPlist("launchctl bootstrap gui/1000 PLIST", f)
	f.runner.AnswerSequence(bootstrap, ioError, &servicekit.Result{})
	_, err := f.mgr.Install(t.Context())
	require.NoError(t, err)
	calls := f.runner.Calls()
	assert.Equal(t, []string{bootstrap, bootstrap}, calls[len(calls)-2:])
	assert.Equal(t, servicekit.LaunchdPoll, f.clock.Elapsed())
}

func TestLaunchdInstallGivesUpRetryingABootstrap(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Darwin, notes)
	bootstrap := withPlist("launchctl bootstrap gui/1000 PLIST", f)
	f.runner.Answer(bootstrap, ioError)
	_, err := f.mgr.Install(t.Context())
	require.ErrorContains(t, err, "the service is not running; start it with `"+bootstrap+"`")
	require.ErrorContains(t, err, "exited 5: Input/output error")
	assert.Less(t, f.clock.Elapsed(), 95*time.Second+servicekit.LaunchdPoll)
	assert.Greater(t, count(f.runner.Calls(), bootstrap), 1)
}

func TestLaunchdFirstInstallDoesNotRetryABootstrap(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Darwin, notes)
	f.runner.Answer(printCmd, notLoaded)
	bootstrap := withPlist("launchctl bootstrap gui/1000 PLIST", f)
	f.runner.Answer(bootstrap, ioError)
	_, err := f.mgr.Install(t.Context())
	require.ErrorContains(t, err, "the service is not running; start it with `"+bootstrap+"`")
	assert.Equal(t, 1, count(f.runner.Calls(), bootstrap))
	assert.Zero(t, f.clock.Elapsed())
}

func TestLaunchdInstallStopsWaitingWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Darwin, notes)
	f.runner.Answer(printCmd, running)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := f.mgr.Install(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "not running")

	f = newFixture(t, servicekit.Darwin, notes)
	bootstrap := withPlist("launchctl bootstrap gui/1000 PLIST", f)
	f.runner.AnswerSequence(printCmd, running, notLoaded)
	f.runner.Answer(bootstrap, ioError)
	_, err = f.mgr.Install(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "Input/output error")
	assert.Equal(t, 1, count(f.runner.Calls(), bootstrap))
}

func TestLaunchdAFailedStartSaysItIsNotRunning(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		printed *servicekit.Result
		fail    string
		op      func(servicekit.Manager) func(context.Context) error
		start   string
	}{
		{"start bootstraps", notLoaded, "launchctl bootstrap gui/1000 PLIST", startOf, "launchctl bootstrap gui/1000 PLIST"},
		{"restart bootstraps", notLoaded, "launchctl bootstrap gui/1000 PLIST", restartOf, "launchctl bootstrap gui/1000 PLIST"},
		{"restart kills and starts", running, "launchctl kickstart -k " + job, restartOf, "launchctl kickstart " + job},
		{"start of a loaded job", running, "launchctl kickstart " + job, startOf, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newInstalled(t, servicekit.Darwin, notes)
			f.runner.Answer(printCmd, tc.printed)
			f.runner.Answer(withPlist(tc.fail, f), ioError)
			err := tc.op(f.mgr)(t.Context())
			require.ErrorContains(t, err, "Input/output error")
			if tc.start == "" {
				assert.NotContains(t, err.Error(), "not running")
				return
			}
			assert.ErrorContains(t, err, "the service is not running; start it with `"+withPlist(tc.start, f)+"`")
			assert.Zero(t, f.clock.Elapsed(), "only a bootstrap after a bootout is retried")
		})
	}
}

func TestShellQuote(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"/Users/ada/Library/LaunchAgents/com.example.x.plist": "/Users/ada/Library/LaunchAgents/com.example.x.plist",
		"/Users/a b/x": "'/Users/a b/x'",
		"/it's/$HOME":  `'/it'\''s/$HOME'`,
		"":             "''",
	} {
		assert.Equal(t, want, servicekit.ShellQuote(in), in)
	}
}

func startOf(m servicekit.Manager) func(context.Context) error   { return m.Start }
func restartOf(m servicekit.Manager) func(context.Context) error { return m.Restart }

func count(calls []string, cmd string) int {
	n := 0
	for _, c := range calls {
		if c == cmd {
			n++
		}
	}
	return n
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
			// The healthy runner's job, loaded until the Stop boots it out.
			"loaded", nil,
			[]string{printCmd, "launchctl kickstart " + job},
			[]string{printCmd, "launchctl kickstart -k " + job},
			[]string{printCmd, "launchctl bootout " + job, printCmd},
		},
		{"not loaded", notLoaded, bootstrap, bootstrap, []string{printCmd}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newInstalled(t, servicekit.Darwin, notes)
			if tc.printed != nil {
				f.runner.Answer(printCmd, tc.printed)
			}
			for _, op := range []struct {
				run  func(context.Context) error
				want []string
			}{{f.mgr.Start, tc.start}, {f.mgr.Restart, tc.restart}, {f.mgr.Stop, tc.stop}, {f.mgr.Uninstall, []string{printCmd}}} {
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
