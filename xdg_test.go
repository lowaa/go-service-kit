package servicekit_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	servicekit "github.com/lowaa/go-service-kit"
)

func TestNewXDGDirsUsesAbsoluteValues(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"XDG_CONFIG_HOME": "/cfg/",
		"XDG_DATA_HOME":   "/data",
		"XDG_STATE_HOME":  "/state//x",
		"XDG_CACHE_HOME":  "/cache",
	}
	got := servicekit.NewXDGDirs("/home/ada", func(name string) string { return env[name] })
	assert.Equal(t, servicekit.XDGDirs{
		Config: "/cfg",
		Data:   "/data",
		State:  "/state/x",
		Cache:  "/cache",
	}, got)
}

func TestNewXDGDirsIgnoresRelativeValues(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"XDG_CONFIG_HOME": "cfg",
		"XDG_DATA_HOME":   "./data",
		"XDG_STATE_HOME":  "../state",
		"XDG_CACHE_HOME":  "cache/here",
	}
	got := servicekit.NewXDGDirs("/home/ada", func(name string) string { return env[name] })
	assert.Equal(t, servicekit.XDGDirs{
		Config: "/home/ada/.config",
		Data:   "/home/ada/.local/share",
		State:  "/home/ada/.local/state",
		Cache:  "/home/ada/.cache",
	}, got)
}

func TestNewXDGDirsIgnoresEmptyAndUnsetValues(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"XDG_CONFIG_HOME": "",
		"XDG_DATA_HOME":   "",
	}
	got := servicekit.NewXDGDirs("/home/ada", func(name string) string { return env[name] })
	assert.Equal(t, servicekit.XDGDirs{
		Config: "/home/ada/.config",
		Data:   "/home/ada/.local/share",
		State:  "/home/ada/.local/state",
		Cache:  "/home/ada/.cache",
	}, got)
}

func TestNewXDGDirsDefaultsFromTheEnvironment(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	t.Setenv("XDG_DATA_HOME", "relative")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "/cache")
	got := servicekit.NewXDGDirs("/home/ada", nil)
	assert.Equal(t, servicekit.XDGDirs{
		Config: "/cfg",
		Data:   "/home/ada/.local/share",
		State:  "/home/ada/.local/state",
		Cache:  "/cache",
	}, got)
}
