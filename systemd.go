package servicekit

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// systemd is the Linux Manager: a user unit driven by `systemctl --user`.
type systemd struct {
	svc  *Service
	host *Host
	cmd  *commander
}

func (s *systemd) unit() string { return s.svc.Name + ".service" }

// UnitPath is in the config directory's systemd/user, one of the directories
// the user manager reads.
func (s *systemd) UnitPath() string {
	return filepath.Join(s.host.configHome(), "systemd", "user", s.unit())
}

func (s *systemd) RuntimeDir() string {
	if s.svc.Systemd.RuntimeDirectory == "" {
		return ""
	}
	return filepath.Join(s.host.runtimeRoot(), strconv.Itoa(s.host.UID), s.svc.Systemd.RuntimeDirectory)
}

func (s *systemd) Logs() string { return "journalctl --user -u " + s.unit() }

func (s *systemd) Install(ctx context.Context) (*Installed, error) {
	if err := s.svc.checkFiles(); err != nil {
		return nil, err
	}
	unit, err := render("systemd.service.tmpl", s.svc)
	if err != nil {
		return nil, err
	}
	if err := s.Preflight(ctx); err != nil {
		return nil, err
	}
	if err := writeFile(s.UnitPath(), unit); err != nil {
		return nil, err
	}
	// enable, then restart rather than `enable --now`: --now leaves an
	// already-running service on the old unit, and restart also starts a
	// stopped one.
	for _, args := range [][]string{{"daemon-reload"}, {"enable", s.unit()}, {"restart", s.unit()}} {
		if _, err := s.systemctl(ctx, args...); err != nil {
			return nil, err
		}
	}
	return &Installed{UnitPath: s.UnitPath(), Linger: s.linger(ctx)}, nil
}

// Preflight also refuses a unit directory the user manager doesn't read. The
// manager looks under its own $XDG_CONFIG_HOME, not the shell's: a variable
// exported only in a shell profile would put the unit where `enable` can't
// see it, and Uninstall couldn't disable it.
func (s *systemd) Preflight(ctx context.Context) error {
	res, err := s.systemctl(ctx, "show-environment")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoServiceManager, err)
	}
	managers := filepath.Join(s.host.Home, ".config")
	for _, line := range strings.Split(res.Stdout, "\n") {
		v, ok := strings.CutPrefix(line, "XDG_CONFIG_HOME=")
		if v = shellUnquote(v); ok && filepath.IsAbs(v) {
			managers = filepath.Clean(v)
		}
	}
	if ours := s.host.configHome(); ours != managers {
		return fmt.Errorf("servicekit: your XDG_CONFIG_HOME is %s but systemd's user manager reads units from "+
			"%s/systemd/user; give the manager the same value (`systemctl --user import-environment "+
			"XDG_CONFIG_HOME`, or a file in ~/.config/environment.d), or unset it in your shell", ours, managers)
	}
	return nil
}

// shellUnquote undoes the $'...' that show-environment puts round a value
// with a space or another special character. An escape for a control
// character is left as it is: no directory the kit accepts has one.
func shellUnquote(v string) string {
	in, ok := strings.CutPrefix(v, "$'")
	if !ok || !strings.HasSuffix(in, "'") {
		return v
	}
	return unescape(strings.TrimSuffix(in, "'"))
}

func (s *systemd) Uninstall(ctx context.Context) error {
	if err := s.onInstalled(ctx, "disable", "--now"); err != nil {
		return err
	}
	if err := removeInstalled(s.UnitPath()); err != nil {
		return err
	}
	_, err := s.systemctl(ctx, "daemon-reload")
	return err
}

func (s *systemd) Start(ctx context.Context) error   { return s.onInstalled(ctx, "start") }
func (s *systemd) Stop(ctx context.Context) error    { return s.onInstalled(ctx, "stop") }
func (s *systemd) Restart(ctx context.Context) error { return s.onInstalled(ctx, "restart") }

// onInstalled runs a systemctl command on the unit, if there is one.
func (s *systemd) onInstalled(ctx context.Context, args ...string) error {
	if err := requireFile(s.UnitPath()); err != nil {
		return err
	}
	_, err := s.systemctl(ctx, append(args, s.unit())...)
	return err
}

func (s *systemd) Status(ctx context.Context) (*Status, error) {
	st := &Status{UnitPath: s.UnitPath(), Linger: s.linger(ctx)}
	var err error
	if st.Installed, err = fileExists(s.UnitPath()); err != nil {
		return nil, err
	}
	if !st.Installed {
		st.State = "not installed"
		return st, nil
	}
	active, err := s.query(ctx, "is-active")
	if err != nil {
		return nil, err
	}
	st.Running, st.State = active.ExitCode == 0, strings.TrimSpace(active.Stdout)
	enabled, err := s.query(ctx, "is-enabled")
	if err != nil {
		return nil, err
	}
	st.Enabled = enabled.ExitCode == 0
	return st, nil
}

// query runs is-active or is-enabled, which answer through the exit code and
// print the state either way: no output at all means systemctl itself failed
// (no user bus, say).
func (s *systemd) query(ctx context.Context, verb string) (*Result, error) {
	args := []string{"--user", verb, s.unit()}
	res, err := s.cmd.run(ctx, "systemctl", args...)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 && strings.TrimSpace(res.Stdout) == "" {
		return nil, exitError(res, "systemctl", args...)
	}
	return res, nil
}

func (s *systemd) systemctl(ctx context.Context, args ...string) (*Result, error) {
	return s.cmd.must(ctx, "systemctl", append([]string{"--user"}, args...)...)
}

// linger asks logind by uid, which needs no $USER.
func (s *systemd) linger(ctx context.Context) Linger {
	res, err := s.cmd.must(ctx, "loginctl", "show-user", strconv.Itoa(s.host.UID), "-p", "Linger")
	if err != nil {
		s.cmd.logger.Debug("linger check failed", "err", err)
		return LingerUnknown
	}
	switch strings.TrimSpace(res.Stdout) {
	case "Linger=yes":
		return LingerOn
	case "Linger=no":
		return LingerOff
	default:
		return LingerUnknown
	}
}

func (s *systemd) InstalledBinary() (string, error) {
	lines, err := s.installedLines("ExecStart=")
	if err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return "", fmt.Errorf("servicekit: %s has no ExecStart", s.UnitPath())
	}
	// The executable is the first word, quoted as systemdExecPath writes it.
	bin, err := systemdUnquote(lines[0][:quotedEnd(lines[0])])
	if err != nil {
		return "", fmt.Errorf("servicekit: %s: ExecStart: %w", s.UnitPath(), err)
	}
	return bin, nil
}

func (s *systemd) InstalledEnv() (map[string]string, error) {
	lines, err := s.installedLines("Environment=")
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	for _, line := range lines {
		assign, err := systemdUnquote(line)
		if err != nil {
			return nil, fmt.Errorf("servicekit: %s: Environment: %w", s.UnitPath(), err)
		}
		name, value, ok := strings.Cut(assign, "=")
		if !ok {
			return nil, fmt.Errorf("servicekit: %s: environment line %q has no =", s.UnitPath(), line)
		}
		env[name] = value
	}
	return env, nil
}

// installedLines are the installed unit's lines that start with prefix,
// without it.
func (s *systemd) installedLines(prefix string) ([]string, error) {
	raw, err := readInstalled(s.UnitPath())
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), prefix); ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// quotedEnd is the index after the double-quoted string v starts with, or
// len(v) when it doesn't end.
func quotedEnd(v string) int {
	for i := 1; i < len(v); i++ {
		switch v[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(v)
}

// systemdUnquote undoes systemdQuote and systemdSpecifiers. It reads what the
// kit writes, not every form systemd accepts, so a unit written by hand may
// be an error.
func systemdUnquote(v string) (string, error) {
	if len(v) < 2 || v[0] != '"' || quotedEnd(v) != len(v) || v[len(v)-1] != '"' {
		return "", fmt.Errorf("%s isn't one double-quoted string", v)
	}
	return strings.ReplaceAll(unescape(v[1:len(v)-1]), "%%", "%"), nil
}

// unescape drops the backslash before each escaped character. One that ends
// v escapes nothing, and stays.
func unescape(v string) string {
	var b strings.Builder
	escaped := false
	for _, c := range []byte(v) {
		if c == '\\' && !escaped {
			escaped = true
			continue
		}
		b.WriteByte(c)
		escaped = false
	}
	if escaped {
		b.WriteByte('\\')
	}
	return b.String()
}
