package servicekit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	servicekit "github.com/lowaa/go-service-kit"
	"github.com/lowaa/go-service-kit/servicekittest"
)

const testUID = 1000

// fixture is a Manager over a temp home and a fake runner. Everything it
// writes is under root.
type fixture struct {
	root, home string
	svc        *servicekit.Service
	host       *servicekit.Host
	runner     *servicekittest.Runner
	mgr        servicekit.Manager
	// clock is the launchd Manager's, so its waits take no time.
	clock *servicekit.FakeClock
}

// notes is a service with a control socket; its fixture has everything but
// a few things left at their defaults.
func notes(home string) *servicekit.Service {
	return &servicekit.Service{
		Name:        "acme-notes",
		Description: "Acme Notes: sync daemon",
		Binary:      filepath.Join(home, "go", "bin", "acme-notes"),
		Args:        []string{"daemon"},
		Env: []servicekit.EnvVar{
			{Name: "XDG_CONFIG_HOME", Value: filepath.Join(home, ".config")},
			{Name: "PATH", Value: filepath.Join(home, "go", "bin") + ":/usr/bin:/bin"},
		},
		StopTimeout: 65 * time.Second,
		Systemd:     servicekit.Systemd{RuntimeDirectory: "acme-notes", PreserveRuntimeDirectory: true},
		Launchd: servicekit.Launchd{
			Label:   "com.example.acme-notes",
			LogFile: filepath.Join(home, "logs", "daemon.log"),
		},
	}
}

// gateway is a hardened service with no runtime directory that keeps trying
// until its address exists.
func gateway(home string) *servicekit.Service {
	return &servicekit.Service{
		Name:        "sample-gateway",
		Description: "Sample Gateway",
		Binary:      filepath.Join(home, ".local", "bin", "sample-gateway"),
		Args:        []string{"serve", "--config", filepath.Join(home, "gateway.yaml")},
		WorkingDir:  filepath.Join(home, "work"),
		StopTimeout: 1500 * time.Millisecond,
		Restart:     servicekit.RestartPolicy{When: servicekit.RestartAlways, Delay: 2500 * time.Millisecond, NoStartLimit: true},
		Systemd: servicekit.Systemd{
			KillMode: servicekit.KillControlGroup,
			Settings: []servicekit.Setting{{Name: "NoNewPrivileges", Value: "yes"}, {Name: "UMask", Value: "0077"}},
		},
		Launchd: servicekit.Launchd{
			Label:   "org.example.gateway",
			LogFile: filepath.Join(home, "gateway.log"),
		},
	}
}

// awkward puts the characters a unit and plist must escape in every value
// that can hold them. systemd refuses quotes and backslashes in an
// executable path outright.
func awkward(home string) *servicekit.Service {
	s := notes(home)
	s.Name = "acme.notes_2"
	s.Description = `100% "notes" & <more> \o/`
	s.Args = []string{"", `$HOME ${HOME} %h`, `a "b" 'c' \d`, ";", "--flag=<&>"}
	s.Env = append(s.Env, servicekit.EnvVar{Name: "AWKWARD", Value: `x=%h $HOME "q" 'r' \s <&> é\`})
	s.Restart.When = servicekit.RestartNever
	return s
}

const awkwardHome = `a b%h$x&<>`

type build func(home string) *servicekit.Service

func newFixture(t *testing.T, goos string, b build) *fixture {
	t.Helper()
	return newFixtureAt(t, goos, "ada", b)
}

func newFixtureAt(t *testing.T, goos, homeName string, b build) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{root: root, home: filepath.Join(root, homeName)}
	f.svc = b(f.home)
	f.host = &servicekit.Host{OS: goos, Home: f.home, UID: testUID}
	require.NoError(t, os.MkdirAll(filepath.Join(f.home, "work"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Dir(f.svc.Binary), 0o700))
	require.NoError(t, os.WriteFile(f.svc.Binary, []byte("#!/bin/sh\n"), 0o700))
	f.runner = servicekittest.NewHealthyRunner(f.svc, f.host)
	f.remake(t)
	return f
}

// remake makes the Manager again after a test changed svc or host.
func (f *fixture) remake(t *testing.T) {
	t.Helper()
	var err error
	f.mgr, err = servicekit.New(f.svc, &servicekit.Options{Host: f.host, Runner: f.runner})
	require.NoError(t, err)
	if f.host.OS == servicekit.Darwin {
		f.clock = servicekit.UseFakeClock(f.mgr)
	}
}

func newInstalled(t *testing.T, goos string, b build) *fixture {
	t.Helper()
	f := newFixture(t, goos, b)
	_, err := f.mgr.Install(t.Context())
	require.NoError(t, err)
	f.runner.Reset()
	return f
}

// stable swaps the temp root for a fixed one, so rendered files compare
// against golden copies.
func (f *fixture) stable(s string) string { return strings.ReplaceAll(s, f.root, "/home") }

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(b)
}
