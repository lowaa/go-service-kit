package servicekit_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	servicekit "github.com/lowaa/go-service-kit"
)

func getenv(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestNewXDGDirsUsesAbsoluteValues(t *testing.T) {
	t.Parallel()
	got := servicekit.NewXDGDirs("/home/ada", getenv(map[string]string{
		"XDG_CONFIG_HOME": "/cfg/",
		"XDG_DATA_HOME":   "/data",
		"XDG_STATE_HOME":  "/state//x",
		"XDG_CACHE_HOME":  "/cache",
	}))
	assert.Equal(t, servicekit.XDGDirs{
		Config: "/cfg",
		Data:   "/data",
		State:  "/state/x",
		Cache:  "/cache",
	}, got)
}

func TestNewXDGDirsIgnoresRelativeValues(t *testing.T) {
	t.Parallel()
	got := servicekit.NewXDGDirs("/home/ada", getenv(map[string]string{
		"XDG_CONFIG_HOME": "cfg",
		"XDG_DATA_HOME":   "./data",
		"XDG_STATE_HOME":  "../state",
		"XDG_CACHE_HOME":  "cache/here",
	}))
	assert.Equal(t, servicekit.XDGDirs{
		Config: "/home/ada/.config",
		Data:   "/home/ada/.local/share",
		State:  "/home/ada/.local/state",
		Cache:  "/home/ada/.cache",
	}, got)
}

func TestNewXDGDirsIgnoresEmptyAndUnsetValues(t *testing.T) {
	t.Parallel()
	got := servicekit.NewXDGDirs("/home/ada", getenv(map[string]string{
		"XDG_CONFIG_HOME": "",
		"XDG_DATA_HOME":   "",
	}))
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

func TestResolveXDGFromEnv(t *testing.T) {
	t.Parallel()
	got := servicekit.ResolveXDG("XDG_CONFIG_HOME", getenv(map[string]string{"XDG_CONFIG_HOME": "/cfg/"}), "/home/ada/.config")
	assert.Equal(t, servicekit.XDGDir{Path: "/cfg", FromEnv: true}, got)
}

func TestResolveXDGIgnoresRelativeValue(t *testing.T) {
	t.Parallel()
	got := servicekit.ResolveXDG("XDG_CONFIG_HOME", getenv(map[string]string{"XDG_CONFIG_HOME": "cfg"}), "/home/ada/.config")
	assert.Equal(t, servicekit.XDGDir{Path: "/home/ada/.config", Ignored: "cfg"}, got)
}

func TestResolveXDGEmptyAndUnsetUseFallback(t *testing.T) {
	t.Parallel()
	for name, vars := range map[string]map[string]string{
		"empty": {"XDG_RUNTIME_DIR": ""},
		"unset": {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := servicekit.ResolveXDG("XDG_RUNTIME_DIR", getenv(vars), "/home/ada/.local/state")
			assert.Equal(t, servicekit.XDGDir{Path: "/home/ada/.local/state"}, got)
		})
	}
}

func TestResolveXDGRuntimeDir(t *testing.T) {
	t.Parallel()
	fallback := "/home/ada/.local/state"
	assert.Equal(t, servicekit.XDGDir{Path: "/run/user/1000", FromEnv: true}, servicekit.ResolveXDG(
		"XDG_RUNTIME_DIR", getenv(map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}), fallback))
	assert.Equal(t, servicekit.XDGDir{Path: fallback, Ignored: "run"}, servicekit.ResolveXDG(
		"XDG_RUNTIME_DIR", getenv(map[string]string{"XDG_RUNTIME_DIR": "run"}), fallback))
}
