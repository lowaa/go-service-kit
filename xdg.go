package servicekit

import (
	"os"
	"path/filepath"
)

// XDGDirs are a user's XDG base directories. An application puts its own
// directory under them.
type XDGDirs struct {
	// Config is XDG_CONFIG_HOME, or ~/.config.
	Config string
	// Data is XDG_DATA_HOME, or ~/.local/share.
	Data string
	// State is XDG_STATE_HOME, or ~/.local/state.
	State string
	// Cache is XDG_CACHE_HOME, or ~/.cache.
	Cache string
}

// NewXDGDirs works out the XDG base directories for home, reading the
// environment with getenv (os.Getenv when nil). The XDG specification says a
// value must be absolute: an unset, empty or relative value is ignored, and
// that directory uses its default under home instead.
func NewXDGDirs(home string, getenv func(string) string) XDGDirs {
	if getenv == nil {
		getenv = os.Getenv
	}
	return XDGDirs{
		Config: xdgDir(getenv, "XDG_CONFIG_HOME", ".config", home),
		Data:   xdgDir(getenv, "XDG_DATA_HOME", filepath.Join(".local", "share"), home),
		State:  xdgDir(getenv, "XDG_STATE_HOME", filepath.Join(".local", "state"), home),
		Cache:  xdgDir(getenv, "XDG_CACHE_HOME", ".cache", home),
	}
}

func xdgDir(getenv func(string) string, name, defaultRel, home string) string {
	if v := getenv(name); filepath.IsAbs(v) {
		return filepath.Clean(v)
	}
	return filepath.Join(home, defaultRel)
}
