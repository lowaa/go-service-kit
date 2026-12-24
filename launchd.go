package servicekit

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// launchd is the macOS Manager: a per-user agent in the gui/<uid> domain.
type launchd struct {
	svc   *Service
	host  *Host
	cmd   *commander
	clock clock
}

// launchdPoll is how often a wait on launchd looks again.
const launchdPoll = 250 * time.Millisecond

// launchctl's exit codes, which are errno values.
const (
	launchctlNoSuchProcess = 3
	launchctlIOError       = 5
	launchctlInProgress    = 36
	// launchctlNoSuchService is the exit code `launchctl print` gives for
	// a job that isn't loaded. Any other failure is an error, not "not
	// loaded": Stop and Uninstall would otherwise report success over a
	// running job.
	launchctlNoSuchService = 113
)

// UnitPath is in ~/Library/LaunchAgents, where launchd loads the user's
// agents from at login.
func (l *launchd) UnitPath() string {
	return filepath.Join(l.host.Home, "Library", "LaunchAgents", l.svc.Launchd.Label+".plist")
}

func (l *launchd) RuntimeDir() string { return "" }
func (l *launchd) Logs() string       { return l.svc.Launchd.LogFile }

func (l *launchd) domain() string { return "gui/" + strconv.Itoa(l.host.UID) }
func (l *launchd) target() string { return l.domain() + "/" + l.svc.Launchd.Label }

func (l *launchd) Install(ctx context.Context) (*Installed, error) {
	if err := l.svc.checkFiles(); err != nil {
		return nil, err
	}
	plist, err := render("launchd.plist.tmpl", l.svc)
	if err != nil {
		return nil, err
	}
	if err := l.Preflight(ctx); err != nil {
		return nil, err
	}
	// launchd opens the log file but won't create its directory.
	if err := os.MkdirAll(filepath.Dir(l.svc.Launchd.LogFile), 0o700); err != nil {
		return nil, fmt.Errorf("servicekit: %w", err)
	}
	// Written before the bootout, so a failed write leaves the old job
	// running.
	if err := writeFile(l.UnitPath(), plist); err != nil {
		return nil, err
	}
	// A loaded job keeps the plist it was bootstrapped with, so a
	// reinstall boots the old one out first. From then on a failure leaves
	// the service off, and the error says so.
	deadline := l.deadline()
	booted, err := l.bootout(ctx, deadline)
	if err != nil {
		if booted {
			err = l.notRunning(err, l.bootstrapCmd())
		}
		return nil, err
	}
	// enable clears a disable left by an earlier `launchctl disable`,
	// which would otherwise make bootstrap refuse.
	if _, err := l.cmd.must(ctx, "launchctl", "enable", l.target()); err != nil {
		return nil, l.notRunning(err, l.bootstrapCmd())
	}
	// launchd can still refuse a bootstrap just after the old job went
	// (exit 5), so only then is it worth trying again. On a first install
	// exit 5 is a real fault, and waiting would only hide it.
	retryUntil := time.Time{}
	if booted {
		retryUntil = deadline
	}
	if err := l.bootstrap(ctx, retryUntil); err != nil {
		return nil, l.notRunning(err, l.bootstrapCmd())
	}
	return &Installed{UnitPath: l.UnitPath(), Linger: LingerNotApplicable}, nil
}

// Preflight checks the user's GUI domain exists: launchd has one only while
// the user is logged in at the Mac, so a login over ssh alone can't
// bootstrap an agent.
func (l *launchd) Preflight(ctx context.Context) error {
	if _, err := l.cmd.must(ctx, "launchctl", "print", l.domain()); err != nil {
		return fmt.Errorf("%w (launchd agents need you logged in at the Mac, not only over ssh): %w",
			ErrNoServiceManager, err)
	}
	return nil
}

func (l *launchd) Uninstall(ctx context.Context) error {
	if err := l.Stop(ctx); err != nil {
		return err
	}
	return removeInstalled(l.UnitPath())
}

// Start loads the job, which starts it (RunAtLoad); a job already loaded
// is kickstarted, which starts it only if it isn't running.
func (l *launchd) Start(ctx context.Context) error { return l.kickstart(ctx) }

// Restart kills a loaded job and starts it again (kickstart -k: launchd
// sends SIGTERM and waits out ExitTimeOut), or loads one that isn't.
func (l *launchd) Restart(ctx context.Context) error { return l.kickstart(ctx, "-k") }

func (l *launchd) kickstart(ctx context.Context, flags ...string) error {
	if err := requireFile(l.UnitPath()); err != nil {
		return err
	}
	loaded, err := l.print(ctx)
	if err != nil {
		return err
	}
	if loaded == nil {
		if err := l.bootstrap(ctx, time.Time{}); err != nil {
			return l.notRunning(err, l.bootstrapCmd())
		}
		return nil
	}
	args := append(append([]string{"kickstart"}, flags...), l.target())
	// A plain kickstart of a running job does nothing, and -k kills it
	// first, so a failed one has left the job off.
	if _, err := l.cmd.must(ctx, "launchctl", args...); err != nil {
		return l.notRunning(err, "launchctl kickstart "+l.target())
	}
	return nil
}

// Stop unloads the job: with KeepAlive set, killing it would only have
// launchd start it again. The plist stays, so it loads again at next login,
// as a stopped systemd unit starts again at boot.
func (l *launchd) Stop(ctx context.Context) error {
	if err := requireFile(l.UnitPath()); err != nil {
		return err
	}
	_, err := l.bootout(ctx, l.deadline())
	return err
}

// launchdState is the job's own state line. Only one tab deep: nested
// sections of `launchctl print` (endpoints, event triggers) have state
// lines of their own.
var launchdState = regexp.MustCompile(`(?m)^\tstate = (.+?)\s*$`)

func (l *launchd) Status(ctx context.Context) (*Status, error) {
	st := &Status{UnitPath: l.UnitPath(), Linger: LingerNotApplicable, State: "not loaded"}
	var err error
	if st.Installed, err = fileExists(l.UnitPath()); err != nil {
		return nil, err
	}
	printed, err := l.print(ctx)
	if err != nil {
		return nil, err
	}
	if printed != nil {
		st.State = "loaded"
		if m := launchdState.FindStringSubmatch(printed.Stdout); m != nil {
			st.State = m[1]
		}
		st.Running = st.State == "running"
	}
	disabled, err := l.disabled(ctx)
	if err != nil {
		return nil, err
	}
	// An installed plist loads at login unless the label is disabled.
	st.Enabled = st.Installed && !disabled
	return st, nil
}

// print returns `launchctl print` for the job, or nil when it isn't loaded.
func (l *launchd) print(ctx context.Context) (*Result, error) {
	res, err := l.cmd.run(ctx, "launchctl", "print", l.target())
	if err != nil {
		return nil, err
	}
	switch res.ExitCode {
	case 0:
		return res, nil
	case launchctlNoSuchService:
		return nil, nil
	default:
		return nil, exitError(res, "launchctl", "print", l.target())
	}
}

// bootstrap loads the job, trying again on exit 5 until retryUntil.
func (l *launchd) bootstrap(ctx context.Context, retryUntil time.Time) error {
	for {
		res, err := l.cmd.run(ctx, "launchctl", "bootstrap", l.domain(), l.UnitPath())
		if err != nil {
			return err
		}
		if res.ExitCode == 0 {
			return nil
		}
		failed := exitError(res, "launchctl", "bootstrap", l.domain(), l.UnitPath())
		if res.ExitCode != launchctlIOError || !l.clock.Now().Before(retryUntil) {
			return failed
		}
		if err := l.clock.Sleep(ctx, launchdPoll); err != nil {
			return fmt.Errorf("%w (gave up retrying: %w)", failed, err)
		}
	}
}

// deadline is when a bootout and what follows it should be over: launchd
// kills the job at its stop timeout, and the commands get their margin.
func (l *launchd) deadline() time.Time { return l.clock.Now().Add(l.cmd.timeout) }

// bootout unloads the job and returns once launchd no longer has it, or
// fails at deadline. `launchctl bootout` itself returns while the job is
// still stopping, and until it has gone a bootstrap fails. booted says
// whether launchd took the bootout, so that the job is, or soon will be,
// off.
func (l *launchd) bootout(ctx context.Context, deadline time.Time) (booted bool, err error) {
	loaded, err := l.print(ctx)
	if err != nil || loaded == nil {
		return false, err
	}
	res, err := l.cmd.run(ctx, "launchctl", "bootout", l.target())
	if err != nil {
		return false, err
	}
	switch res.ExitCode {
	// Gone by itself since the print, or still on its way out.
	case 0, launchctlNoSuchProcess, launchctlNoSuchService, launchctlInProgress:
	default:
		return false, exitError(res, "launchctl", "bootout", l.target())
	}
	return true, l.waitUnloaded(ctx, deadline)
}

func (l *launchd) waitUnloaded(ctx context.Context, deadline time.Time) error {
	for {
		loaded, err := l.print(ctx)
		if err != nil || loaded == nil {
			return err
		}
		if !l.clock.Now().Before(deadline) {
			return fmt.Errorf("servicekit: launchd still has %s %s after its bootout", l.target(), l.cmd.timeout)
		}
		if err := l.clock.Sleep(ctx, launchdPoll); err != nil {
			return fmt.Errorf("servicekit: waiting for launchd to let go of %s: %w", l.target(), err)
		}
	}
}

func (l *launchd) bootstrapCmd() string {
	return "launchctl bootstrap " + l.domain() + " " + shellQuote(l.UnitPath())
}

// notRunning is err, saying that the service is left off and how to start
// it: a person reads it, and an application may be in no state to.
func (l *launchd) notRunning(err error, start string) error {
	return fmt.Errorf("servicekit: the service is not running; start it with `%s`: %w", start, err)
}

// disabled reads the domain's disabled list, whose lines look like
// `"com.example.app" => disabled` (or `=> true` on older macOS).
func (l *launchd) disabled(ctx context.Context) (bool, error) {
	res, err := l.cmd.must(ctx, "launchctl", "print-disabled", l.domain())
	if err != nil {
		return false, err
	}
	prefix := strconv.Quote(l.svc.Launchd.Label) + " =>"
	for _, line := range strings.Split(res.Stdout, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), prefix); ok {
			v = strings.TrimSpace(v)
			return v == "disabled" || v == "true", nil
		}
	}
	return false, nil
}

func (l *launchd) InstalledBinary() (string, error) {
	top, err := l.readPlist()
	if err != nil {
		return "", err
	}
	args := plistValue(top, "ProgramArguments")
	if args == nil || len(args.Nodes) == 0 || args.Nodes[0].XMLName.Local != "string" {
		return "", fmt.Errorf("servicekit: %s has no ProgramArguments to run", l.UnitPath())
	}
	return args.Nodes[0].Text, nil
}

func (l *launchd) InstalledEnv() (map[string]string, error) {
	top, err := l.readPlist()
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	dict := plistValue(top, "EnvironmentVariables")
	if dict == nil {
		return env, nil
	}
	vars := dict.Nodes
	for i := 0; i < len(vars); i += 2 {
		if i+1 == len(vars) || vars[i].XMLName.Local != "key" || vars[i+1].XMLName.Local != "string" {
			return nil, fmt.Errorf("servicekit: %s: EnvironmentVariables isn't key/string pairs", l.UnitPath())
		}
		env[vars[i].Text] = vars[i+1].Text
	}
	return env, nil
}

// plistNode is any plist element, for walking the document generically.
type plistNode struct {
	XMLName xml.Name
	Text    string      `xml:",chardata"`
	Nodes   []plistNode `xml:",any"`
}

// readPlist is the elements of the installed plist's top-level dict.
func (l *launchd) readPlist() ([]plistNode, error) {
	raw, err := readInstalled(l.UnitPath())
	if err != nil {
		return nil, err
	}
	var doc struct {
		Dict *plistNode `xml:"dict"`
	}
	if err = xml.Unmarshal(raw, &doc); err == nil && doc.Dict == nil {
		err = errors.New("no dict in the plist")
	}
	if err != nil {
		return nil, fmt.Errorf("servicekit: %s: %w", l.UnitPath(), err)
	}
	return doc.Dict.Nodes, nil
}

// plistValue is the element after key in a dict's elements, or nil.
func plistValue(dict []plistNode, key string) *plistNode {
	for i := 0; i+1 < len(dict); i++ {
		if dict[i].XMLName.Local == "key" && dict[i].Text == key {
			return &dict[i+1]
		}
	}
	return nil
}
