package servicekit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	namePattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,199}$`)
	envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	settingPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
)

// maxWait is the longest stop timeout or restart delay: far past any sane one,
// and far short of overflowing when a margin is added.
const maxWait = 24 * time.Hour

// ownSettings are the [Service] settings the kit writes, or whose value it
// reports, with the ones that change the same thing by another name.
var ownSettings = []string{
	"Type", "ExecStart", "WorkingDirectory", "Environment",
	"Restart", "RestartSec", "KillMode", "TimeoutStopSec", "TimeoutSec",
	"RuntimeDirectory", "RuntimeDirectoryMode", "RuntimeDirectoryPreserve",
	"StandardOutput", "StandardError",
	// Where these were read before systemd moved them to [Unit].
	"StartLimitInterval", "StartLimitBurst",
}

// check refuses what the unit or plist of goos can't carry. s has its
// defaults.
func (s *Service) check(goos string) error {
	if err := checkName("name", s.Name); err != nil {
		return err
	}
	if strings.HasSuffix(s.Name, ".service") {
		return fmt.Errorf("servicekit: the name %q must leave out .service", s.Name)
	}
	if err := s.checkValues(); err != nil {
		return err
	}
	if err := s.checkEnv(); err != nil {
		return err
	}
	if s.StopTimeout < 0 || s.Restart.Delay < 0 || s.StopTimeout > maxWait || s.Restart.Delay > maxWait {
		return fmt.Errorf("servicekit: a stop timeout or restart delay must be from 0 to %s", maxWait)
	}
	switch s.Restart.When {
	case RestartOnFailure, RestartAlways, RestartNever:
	default:
		return fmt.Errorf("servicekit: unknown restart policy %q", s.Restart.When)
	}
	if goos == Darwin {
		return s.Launchd.check()
	}
	return s.checkSystemd()
}

func (s *Service) checkValues() error {
	values := append([]string{s.Description, s.Binary, s.WorkingDir}, s.Args...)
	for _, v := range values {
		if err := checkText(v); err != nil {
			return err
		}
	}
	for what, path := range map[string]string{"binary": s.Binary, "working directory": s.WorkingDir} {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("servicekit: the %s must be an absolute path, got %q", what, path)
		}
	}
	return nil
}

func (s *Service) checkEnv() error {
	seen := map[string]bool{}
	for _, e := range s.Env {
		if !envNamePattern.MatchString(e.Name) {
			return fmt.Errorf("servicekit: %q isn't an environment variable name", e.Name)
		}
		if seen[e.Name] {
			return fmt.Errorf("servicekit: the environment sets %s twice", e.Name)
		}
		seen[e.Name] = true
		if err := checkText(e.Value); err != nil {
			return fmt.Errorf("%w (in %s)", err, e.Name)
		}
	}
	return nil
}

func (s *Service) checkSystemd() error {
	// systemd refuses these in an executable path however they're quoted.
	if strings.ContainsAny(s.Binary, `"'\`) {
		return fmt.Errorf("servicekit: systemd can't run %s: its path has a quote or backslash", s.Binary)
	}
	// Written unquoted, as these settings take no quotes.
	for _, v := range []string{s.Description, s.WorkingDir} {
		if err := checkLine(v); err != nil {
			return err
		}
	}
	sd := &s.Systemd
	if sd.KillMode != KillMixed && sd.KillMode != KillControlGroup {
		return fmt.Errorf("servicekit: unknown kill mode %q", sd.KillMode)
	}
	if err := s.checkRuntimeDirectory(); err != nil {
		return err
	}
	for _, set := range sd.Settings {
		if !settingPattern.MatchString(set.Name) {
			return fmt.Errorf("servicekit: %q isn't a systemd setting name", set.Name)
		}
		if slices.Contains(ownSettings, set.Name) {
			return fmt.Errorf("servicekit: %s can't be a further setting: the kit writes it", set.Name)
		}
		if err := errors.Join(checkText(set.Value), checkLine(set.Value)); err != nil {
			return fmt.Errorf("%w (in %s)", err, set.Name)
		}
	}
	return nil
}

func (s *Service) checkRuntimeDirectory() error {
	if s.Systemd.RuntimeDirectory == "" {
		if s.Systemd.PreserveRuntimeDirectory {
			return errors.New("servicekit: there is no runtime directory to preserve")
		}
		return nil
	}
	if err := checkName("runtime directory", s.Systemd.RuntimeDirectory); err != nil {
		return err
	}
	// systemd makes the directory under its own XDG_RUNTIME_DIR, so the
	// service would look for it in another place.
	if slices.ContainsFunc(s.Env, func(e EnvVar) bool { return e.Name == "XDG_RUNTIME_DIR" }) {
		return errors.New("servicekit: the environment can't set XDG_RUNTIME_DIR for a service with a runtime directory: systemd sets it")
	}
	return nil
}

func (l *Launchd) check() error {
	if err := checkName("launchd label", l.Label); err != nil {
		return err
	}
	if !filepath.IsAbs(l.LogFile) {
		return fmt.Errorf("servicekit: the launchd log file must be an absolute path, got %q", l.LogFile)
	}
	return checkText(l.LogFile)
}

func checkName(what, v string) error {
	if !namePattern.MatchString(v) {
		return fmt.Errorf("servicekit: the %s must be letters, digits, dots, underscores and dashes, got %q", what, v)
	}
	return nil
}

// checkText refuses what neither format can carry, rather than have the
// service run with something else than it was given. encoding/xml would
// replace the noncharacters without a word.
func checkText(v string) error {
	if !utf8.ValidString(v) {
		return fmt.Errorf("servicekit: %q isn't valid UTF-8", v)
	}
	if strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) || r == '\uFFFE' || r == '\uFFFF' }) {
		return fmt.Errorf("servicekit: %q contains a control character, which a service file can't carry", v)
	}
	return nil
}

// checkLine refuses what systemd would change in an unquoted value: a
// trailing backslash joins the next line to it, and outer space is dropped.
func checkLine(v string) error {
	if strings.HasSuffix(v, `\`) || strings.TrimSpace(v) != v {
		return fmt.Errorf("servicekit: %q ends in a backslash or has outer space, which systemd would not keep", v)
	}
	return nil
}

// checkFiles refuses a binary or directory the service manager couldn't
// use, before anything replaces a working unit.
func (s *Service) checkFiles() error {
	info, err := os.Stat(s.Binary)
	if err != nil {
		return fmt.Errorf("servicekit: the binary: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("servicekit: the binary %s isn't an executable file", s.Binary)
	}
	if info, err = os.Stat(s.WorkingDir); err != nil {
		return fmt.Errorf("servicekit: the working directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("servicekit: the working directory %s isn't a directory", s.WorkingDir)
	}
	return nil
}
