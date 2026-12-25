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

// XDGDir is one XDG base directory and how it was resolved.
type XDGDir struct {
	// Path is the absolute directory: the variable's value, or the fallback.
	Path string
	// FromEnv is true when the variable held the absolute value in Path;
	// false when the fallback was used.
	FromEnv bool
	// Ignored is the variable's non-empty value when it was relative and so
	// ignored, as the XDG specification says. Empty otherwise.
	Ignored string
}

// ResolveXDG resolves one XDG base directory variable, reading the
// environment with getenv (os.Getenv when nil). The XDG specification says a
// value must be absolute: an unset, empty or relative value is ignored, and
// fallback is used instead.
func ResolveXDG(name string, getenv func(string) string, fallback string) XDGDir {
	if getenv == nil {
		getenv = os.Getenv
	}
	v := getenv(name)
	if filepath.IsAbs(v) {
		return XDGDir{Path: filepath.Clean(v), FromEnv: true}
	}
	if v != "" {
		return XDGDir{Path: fallback, Ignored: v}
	}
	return XDGDir{Path: fallback}
}

// NewXDGDirs works out the standard XDG base directories for home, reading
// the environment with getenv (os.Getenv when nil).
func NewXDGDirs(home string, getenv func(string) string) XDGDirs {
	return XDGDirs{
		Config: ResolveXDG("XDG_CONFIG_HOME", getenv, filepath.Join(home, ".config")).Path,
		Data:   ResolveXDG("XDG_DATA_HOME", getenv, filepath.Join(home, ".local", "share")).Path,
		State:  ResolveXDG("XDG_STATE_HOME", getenv, filepath.Join(home, ".local", "state")).Path,
		Cache:  ResolveXDG("XDG_CACHE_HOME", getenv, filepath.Join(home, ".cache")).Path,
	}
}
