package servicekit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// The operating systems the kit has a service manager for, as runtime.GOOS
// spells them.
const (
	Linux  = "linux"
	Darwin = "darwin"
)

// Host is the machine and user a service is installed for.
type Host struct {
	// OS is Linux or Darwin.
	OS string
	// Home is the user's home directory.
	Home string
	UID  int
	// ConfigHome is the user's XDG config directory, whose systemd/user
	// holds the unit. ~/.config when empty; not used on macOS.
	ConfigHome string
	// RuntimeRoot is where logind keeps each user's runtime directory:
	// /run/user when empty.
	RuntimeRoot string
}

// CurrentHost is this machine and the user running the process.
func CurrentHost() (*Host, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("servicekit: %w", err)
	}
	h := &Host{OS: runtime.GOOS, Home: home, UID: os.Getuid()}
	// The XDG spec has a relative value ignored.
	if c := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(c) {
		h.ConfigHome = c
	}
	return h, nil
}

func (h *Host) check() error {
	if !filepath.IsAbs(h.Home) {
		return fmt.Errorf("servicekit: the home directory must be an absolute path, got %q", h.Home)
	}
	if h.ConfigHome != "" && !filepath.IsAbs(h.ConfigHome) {
		return fmt.Errorf("servicekit: the config directory must be an absolute path, got %q", h.ConfigHome)
	}
	if h.UID < 0 {
		return errors.New("servicekit: the host has no user id")
	}
	return nil
}

func (h *Host) configHome() string {
	if h.ConfigHome == "" {
		return filepath.Join(h.Home, ".config")
	}
	return filepath.Clean(h.ConfigHome)
}

func (h *Host) runtimeRoot() string {
	if h.RuntimeRoot == "" {
		return "/run/user"
	}
	return h.RuntimeRoot
}
