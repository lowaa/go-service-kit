package servicekit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// ErrNotInstalled means there is no unit or plist to act on.
var ErrNotInstalled = errors.New("servicekit: the service is not installed")

// ErrUnsupported means the kit has no service manager for this OS.
var ErrUnsupported = errors.New("servicekit: no service manager for this OS")

// ErrNoServiceManager means the per-user service manager didn't answer: no
// systemd user session, or no launchd GUI domain (a login over ssh only).
var ErrNoServiceManager = errors.New("servicekit: the per-user service manager isn't reachable")

const (
	// DefaultStopTimeout is the stop timeout of a Service that sets none.
	DefaultStopTimeout = 30 * time.Second
	// DefaultRestartDelay is the restart delay of a policy that sets none.
	DefaultRestartDelay = 5 * time.Second
)

// Service is what an application wants run. New checks and copies it.
type Service struct {
	// Name names the systemd unit, without ".service": letters, digits,
	// ".", "_" and "-".
	Name string
	// Description is one line for the user. Name when empty.
	Description string
	// Binary is the absolute path of the executable. BinaryFinder finds the
	// running one in a form that survives a package manager's upgrade.
	Binary string
	// Args are the arguments that make Binary run in the foreground.
	Args []string
	// Env is written into the unit or plist, which is only as private as a
	// file in the user's home: never put a secret in it. The service gets
	// little else, so most applications need PATH (see CleanPATH).
	Env []EnvVar
	// WorkingDir is absolute and exists. The user's home when empty.
	WorkingDir string
	// StopTimeout is how long the service manager waits after SIGTERM
	// before it kills, rounded up to a second. Set it above the
	// application's own worst-case shutdown. At most a day, and
	// DefaultStopTimeout when zero.
	StopTimeout time.Duration
	Restart     RestartPolicy
	// Systemd is used only on Linux, and Launchd only on macOS.
	Systemd Systemd
	Launchd Launchd
}

// EnvVar is one environment variable.
type EnvVar struct {
	Name  string
	Value string
}

// RestartWhen says which exits the service manager restarts the service
// after. Stopping it through the service manager is never one of them.
type RestartWhen string

const (
	// RestartOnFailure restarts after a crash or a non-zero exit. It is the
	// default.
	RestartOnFailure RestartWhen = "on-failure"
	// RestartAlways restarts after any exit.
	RestartAlways RestartWhen = "always"
	// RestartNever leaves the service down.
	RestartNever RestartWhen = "no"
)

// RestartPolicy is what the service manager does when the service exits by
// itself.
type RestartPolicy struct {
	// When is RestartOnFailure when empty.
	When RestartWhen
	// Delay is the wait before a restart: DefaultRestartDelay when zero.
	// launchd has no such wait, only a least time between two starts, so
	// there it is that, rounded up to a second, and launchd's own (10s)
	// when zero. At most a day.
	Delay time.Duration
	// NoStartLimit keeps systemd trying for ever, for a service that can't
	// start until something else is there, such as a network address at
	// boot. Without it systemd's own limit holds (by default, 5 starts in
	// 10s), after which the service stays failed. launchd has no limit.
	NoStartLimit bool
}

// KillMode is which of the service's processes systemd signals on a stop.
type KillMode string

const (
	// KillMixed sends SIGTERM to the main process alone, so that it can
	// stop its children in order, and SIGKILL to whatever is left at the
	// timeout. It is the default.
	KillMixed KillMode = "mixed"
	// KillControlGroup sends both to every process of the service.
	KillControlGroup KillMode = "control-group"
)

// Systemd is what only a systemd unit has.
type Systemd struct {
	// RuntimeDirectory, when set, is a directory systemd makes for the
	// service under $XDG_RUNTIME_DIR, mode 0700, e.g. for a control socket.
	// One name, as Service.Name is spelt.
	RuntimeDirectory string
	// PreserveRuntimeDirectory keeps it when the service stops, for one
	// that holds a lock file which a process started by hand also takes.
	PreserveRuntimeDirectory bool
	// KillMode is KillMixed when empty.
	KillMode KillMode
	// Settings are further [Service] settings, such as NoNewPrivileges=yes
	// or UMask=0077, written in order. One the kit writes itself is refused.
	Settings []Setting
}

// Setting is a line of a unit's [Service] section. Value is in systemd's own
// syntax: it is written as given, so systemd expands its %-specifiers and
// splits it as that setting does. Don't build one from untrusted input.
type Setting struct {
	Name  string
	Value string
}

// Launchd is what only a launchd agent has.
type Launchd struct {
	// Label is the job's reverse-DNS label, and names the plist. Required
	// on macOS.
	Label string
	// LogFile is the absolute path that stdout and stderr are appended to:
	// launchd discards them otherwise. Required on macOS. On Linux the
	// journal keeps them.
	LogFile string
}

// Manager installs, removes and controls one service. Every command it runs
// is limited to the stop timeout plus a margin. On macOS a reinstall, a Stop
// and an Uninstall also wait, within that limit, until launchd has let go of
// the old process. Except for Install,
// Preflight, Status, UnitPath, RuntimeDir and Logs, every method returns
// ErrNotInstalled when there is no unit or plist.
type Manager interface {
	// Install writes the unit or plist, enables it, and starts or restarts
	// the service, so a reinstall takes up a new binary or environment.
	Install(ctx context.Context) (*Installed, error)
	// Uninstall stops and disables the service and removes its file, and
	// nothing else of the application's.
	Uninstall(ctx context.Context) error
	Start(ctx context.Context) error
	// Stop stops the service until it is started, or the user's next login
	// or boot.
	Stop(ctx context.Context) error
	// Restart restarts a running service, or starts a stopped one, on the
	// unit as installed.
	Restart(ctx context.Context) error
	Status(ctx context.Context) (*Status, error)
	// Preflight checks that the service manager would take an install,
	// without changing anything: it answers (else ErrNoServiceManager), and
	// it reads units from where Install writes them.
	Preflight(ctx context.Context) error
	// InstalledBinary is the binary the installed service runs, read back
	// from its file.
	InstalledBinary() (string, error)
	// InstalledEnv is the environment written into the installed service's
	// file. An application compares it with its own to spot a shell that
	// resolves other paths than the service does.
	InstalledEnv() (map[string]string, error)
	// UnitPath is where the unit or plist lives.
	UnitPath() string
	// RuntimeDir is the absolute path of Systemd.RuntimeDirectory for the
	// service, whatever XDG_RUNTIME_DIR is in this shell. Empty when the
	// service has none, and on macOS.
	RuntimeDir() string
	// Logs is where the service's output goes, for the user: the journalctl
	// command that shows it, or the log file.
	Logs() string
}

// Linger is whether systemd keeps the user's services running with nobody
// logged in. The kit reports it and never switches it on: it changes how the
// whole account behaves, so it is the user's call.
type Linger string

const (
	// LingerOn means the service runs from boot and survives logout.
	LingerOn Linger = "on"
	// LingerOff means the service stops when the user's last session ends.
	LingerOff Linger = "off"
	// LingerUnknown means loginctl couldn't say.
	LingerUnknown Linger = "unknown"
	// LingerNotApplicable is macOS, where agents run while the user is
	// logged in at the Mac.
	LingerNotApplicable Linger = "n/a"
)

// Installed is what Install wrote.
type Installed struct {
	UnitPath string
	Linger   Linger
}

// Status is the service's state.
type Status struct {
	UnitPath  string
	Installed bool
	Enabled   bool
	Running   bool
	// State is the service manager's own word for it ("active", "failed",
	// "running", ...), for the user.
	State  string
	Linger Linger
}

// Options replace what New otherwise takes from the running system.
type Options struct {
	// Host is CurrentHost's when nil.
	Host *Host
	// Runner runs the service manager's commands: Exec when nil.
	Runner Runner
	// Logger gets a debug line per command. Nothing is logged when nil.
	Logger *slog.Logger
}

// New returns the Manager of svc for the host's OS. It refuses a service the
// OS's service manager couldn't carry, except for a Binary or WorkingDir that
// isn't there: only Install needs those. opts may be nil.
func New(svc *Service, opts *Options) (Manager, error) {
	if svc == nil {
		return nil, errors.New("servicekit: New needs a Service")
	}
	if opts == nil {
		opts = &Options{}
	}
	host := opts.Host
	if host == nil {
		var err error
		if host, err = CurrentHost(); err != nil {
			return nil, err
		}
	}
	if host.OS != Linux && host.OS != Darwin {
		return nil, fmt.Errorf("%w: %s", ErrUnsupported, host.OS)
	}
	if err := host.check(); err != nil {
		return nil, err
	}
	s := svc.withDefaults(host)
	if err := s.check(host.OS); err != nil {
		return nil, err
	}
	cmd := &commander{runner: opts.Runner, logger: opts.Logger, timeout: s.StopTimeout + commandMargin}
	if cmd.runner == nil {
		cmd.runner = Exec{}
	}
	if cmd.logger == nil {
		cmd.logger = slog.New(slog.DiscardHandler)
	}
	h := *host
	if h.OS == Darwin {
		return &launchd{svc: s, host: &h, cmd: cmd, clock: realClock{}}, nil
	}
	return &systemd{svc: s, host: &h, cmd: cmd}, nil
}

// withDefaults is a copy of s, its slices too, with the zero values filled
// in.
func (s *Service) withDefaults(host *Host) *Service {
	c := *s
	c.Args = append([]string(nil), s.Args...)
	c.Env = append([]EnvVar(nil), s.Env...)
	c.Systemd.Settings = append([]Setting(nil), s.Systemd.Settings...)
	if c.Description == "" {
		c.Description = c.Name
	}
	if c.WorkingDir == "" {
		c.WorkingDir = host.Home
	}
	if c.StopTimeout == 0 {
		c.StopTimeout = DefaultStopTimeout
	}
	if c.Restart.When == "" {
		c.Restart.When = RestartOnFailure
	}
	if c.Restart.Delay == 0 && host.OS == Linux {
		c.Restart.Delay = DefaultRestartDelay
	}
	if c.Systemd.KillMode == "" {
		c.Systemd.KillMode = KillMixed
	}
	return &c
}
