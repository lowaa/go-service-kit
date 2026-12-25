package servicekit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	servicekit "github.com/lowaa/go-service-kit"
)

func TestNewRefusesWhatTheServiceManagerCannotCarry(t *testing.T) {
	t.Parallel()
	const linux, darwin = servicekit.Linux, servicekit.Darwin
	type svc = servicekit.Service
	env := func(name, value string) func(*svc) {
		return func(s *svc) { s.Env = append(s.Env, servicekit.EnvVar{Name: name, Value: value}) }
	}
	setting := func(name, value string) func(*svc) {
		return func(s *svc) { s.Systemd.Settings = []servicekit.Setting{{Name: name, Value: value}} }
	}
	for name, tc := range map[string]struct {
		goos   string
		change func(*svc)
		want   string
	}{
		"no name":                 {linux, func(s *svc) { s.Name = "" }, "the name must be"},
		"path in the name":        {linux, func(s *svc) { s.Name = "../x" }, "the name must be"},
		"name of 201 characters":  {linux, func(s *svc) { s.Name = strings.Repeat("x", 201) }, "the name must be"},
		"suffixed name":           {linux, func(s *svc) { s.Name = "x.service" }, "leave out .service"},
		"relative binary":         {linux, func(s *svc) { s.Binary = "acme" }, "binary must be an absolute path"},
		"quote in the binary":     {linux, func(s *svc) { s.Binary = "/it's/acme" }, "quote or backslash"},
		"double quote in binary":  {linux, func(s *svc) { s.Binary = `/a"b/acme` }, "quote or backslash"},
		"backslash in the binary": {linux, func(s *svc) { s.Binary = `/a\b/acme` }, "quote or backslash"},
		"relative working dir":    {linux, func(s *svc) { s.WorkingDir = "work" }, "working directory must be an absolute"},
		"joining working dir":     {linux, func(s *svc) { s.WorkingDir = `/work\` }, "ends in a backslash"},
		"padded description":      {linux, func(s *svc) { s.Description = " x" }, "outer space"},
		"newline in description":  {linux, func(s *svc) { s.Description = "x\nExecStartPre=/bin/evil" }, "control character"},
		"newline in an argument":  {linux, func(s *svc) { s.Args = []string{"a\nb"} }, "control character"},
		"newline in a value":      {linux, env("A", "x\nExecStartPre=/bin/evil"), "control character"},
		"invalid UTF-8":           {darwin, env("A", "\xff"), "valid UTF-8"},
		"noncharacter":            {darwin, env("A", "\uFFFE"), "control character"},
		"odd variable name":       {linux, env("A B", "x"), "variable name"},
		"variable set twice":      {linux, env("PATH", "/bin"), "sets PATH twice"},
		"runtime dir overridden":  {linux, env("XDG_RUNTIME_DIR", "/tmp"), "can't set XDG_RUNTIME_DIR"},
		"runtime dir path":        {linux, func(s *svc) { s.Systemd.RuntimeDirectory = "a/b" }, "runtime directory must be"},
		"nothing to preserve":     {linux, func(s *svc) { s.Systemd.RuntimeDirectory = "" }, "no runtime directory"},
		"negative stop timeout":   {linux, func(s *svc) { s.StopTimeout = -1 }, "from 0 to"},
		"negative delay":          {linux, func(s *svc) { s.Restart.Delay = -1 }, "from 0 to"},
		"endless stop timeout":    {linux, func(s *svc) { s.StopTimeout = 1<<63 - 1 }, "from 0 to"},
		"endless delay":           {linux, func(s *svc) { s.Restart.Delay = 25 * time.Hour }, "from 0 to"},
		"unknown restart":         {linux, func(s *svc) { s.Restart.When = "sometimes" }, "unknown restart policy"},
		"unknown kill mode":       {linux, func(s *svc) { s.Systemd.KillMode = "none" }, "unknown kill mode"},
		"setting with a newline":  {linux, setting("UMask", "0077\nExecStartPre=/bin/evil"), "control character"},
		"setting that joins":      {linux, setting("UMask", `0077\`), "ends in a backslash"},
		"setting with a bad name": {linux, setting("[Install]\nX", "y"), "setting name"},
		"no label":                {darwin, func(s *svc) { s.Launchd.Label = "" }, "launchd label must be"},
		"label out of its folder": {darwin, func(s *svc) { s.Launchd.Label = "../x" }, "launchd label must be"},
		"path in the label":       {darwin, func(s *svc) { s.Launchd.Label = "a/b" }, "launchd label must be"},
		"no log file":             {darwin, func(s *svc) { s.Launchd.LogFile = "" }, "log file must be an absolute"},
		"newline in the log file": {darwin, func(s *svc) { s.Launchd.LogFile = "/a\nb" }, "control character"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := notes("/home/ada")
			tc.change(s)
			_, err := servicekit.New(s, &servicekit.Options{Host: &servicekit.Host{OS: tc.goos, Home: "/home/ada"}})
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// The names are spelt out, so dropping one from the kit's list fails here.
func TestNewRefusesASettingTheKitWrites(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"Type", "ExecStart", "WorkingDirectory", "Environment",
		"Restart", "RestartSec", "KillMode", "TimeoutStopSec", "TimeoutSec",
		"RuntimeDirectory", "RuntimeDirectoryMode", "RuntimeDirectoryPreserve",
		"StandardOutput", "StandardError",
		"StartLimitInterval", "StartLimitBurst",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := notes("/h")
			s.Systemd.Settings = []servicekit.Setting{{Name: name, Value: "1"}}
			_, err := servicekit.New(s, &servicekit.Options{Host: &servicekit.Host{OS: servicekit.Linux, Home: "/h"}})
			require.ErrorContains(t, err, name+" can't be a further setting")
		})
	}
}

func TestNewTakesANameOf200Characters(t *testing.T) {
	t.Parallel()
	s := notes("/h")
	s.Name = strings.Repeat("x", 200)
	_, err := servicekit.New(s, &servicekit.Options{Host: &servicekit.Host{OS: servicekit.Linux, Home: "/h"}})
	require.NoError(t, err)
}

func TestNewRefusesAHostItCannotUse(t *testing.T) {
	t.Parallel()
	_, err := servicekit.New(nil, nil)
	require.ErrorContains(t, err, "needs a Service")
	_, err = servicekit.New(notes("/h"), &servicekit.Options{Host: &servicekit.Host{OS: "windows", Home: "/h"}})
	require.ErrorIs(t, err, servicekit.ErrUnsupported)
	for want, h := range map[string]*servicekit.Host{
		"home directory":   {OS: servicekit.Linux, Home: "h"},
		"config directory": {OS: servicekit.Linux, Home: "/h", ConfigHome: "c"},
		"no user id":       {OS: servicekit.Linux, Home: "/h", UID: -1},
	} {
		_, err = servicekit.New(notes("/h"), &servicekit.Options{Host: h})
		require.ErrorContains(t, err, want)
	}
}

// What only one service manager needs isn't asked of an application that
// runs under the other.
func TestSettingsOfTheOtherServiceManagerAreNotChecked(t *testing.T) {
	t.Parallel()
	s := notes("/h")
	s.Launchd = servicekit.Launchd{}
	_, err := servicekit.New(s, &servicekit.Options{Host: &servicekit.Host{OS: servicekit.Linux, Home: "/h"}})
	require.NoError(t, err)
	s = notes("/h")
	s.Systemd.RuntimeDirectory = "a/b"
	_, err = servicekit.New(s, &servicekit.Options{Host: &servicekit.Host{OS: servicekit.Darwin, Home: "/h"}})
	require.NoError(t, err)
}

// An install that can't work must leave a working one alone.
func TestInstallChecksTheFilesBeforeItChangesAnything(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		breakIt func(*testing.T, *fixture)
		want    string
	}{
		"missing binary": {func(t *testing.T, f *fixture) { require.NoError(t, os.Remove(f.svc.Binary)) }, "no such file"},
		"not executable": {func(t *testing.T, f *fixture) { require.NoError(t, os.Chmod(f.svc.Binary, 0o600)) }, "isn't an executable"},
		"a directory": {func(t *testing.T, f *fixture) {
			f.svc.Binary = f.home
			f.remake(t)
		}, "isn't an executable"},
		"missing working dir": {func(t *testing.T, f *fixture) {
			require.NoError(t, os.Remove(filepath.Join(f.home, "work")))
		}, "the working directory"},
		"working dir is a file": {func(t *testing.T, f *fixture) {
			f.svc.WorkingDir = f.svc.Binary
			f.remake(t)
		}, "isn't a directory"},
	} {
		for _, goos := range []string{servicekit.Linux, servicekit.Darwin} {
			t.Run(goos+" "+name, func(t *testing.T) {
				t.Parallel()
				f := newFixture(t, goos, gateway)
				tc.breakIt(t, f)
				_, err := f.mgr.Install(t.Context())
				require.ErrorContains(t, err, tc.want)
				assert.NoFileExists(t, f.mgr.UnitPath())
				assert.Empty(t, f.runner.Calls())
			})
		}
	}
}

func TestDefaults(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Linux, func(home string) *servicekit.Service {
		return &servicekit.Service{Name: "plain", Binary: filepath.Join(home, "plain")}
	})
	_, err := f.mgr.Install(t.Context())
	require.NoError(t, err)
	unit := readFile(t, f.mgr.UnitPath())
	for _, line := range []string{
		"Description=plain", "WorkingDirectory=" + f.home, "Restart=on-failure", "RestartSec=5000ms",
		"TimeoutStopSec=30s", "KillMode=mixed",
	} {
		assert.Contains(t, unit, line+"\n")
	}
	assert.NotContains(t, unit, "RuntimeDirectory")
	assert.NotContains(t, unit, "StartLimit")
	assert.Empty(t, f.mgr.RuntimeDir())
	assert.Equal(t, 30*time.Second, servicekit.DefaultStopTimeout)
}

// New copies the service, so a caller that goes on to change its own can't
// get past the checks.
func TestNewCopiesTheService(t *testing.T) {
	t.Parallel()
	f := newFixture(t, servicekit.Linux, gateway)
	f.svc.Args[0] = "a\nExecStartPre=/bin/evil"
	f.svc.Systemd.Settings[0].Name = "ExecStartPre"
	_, err := f.mgr.Install(t.Context())
	require.NoError(t, err)
	assert.NotContains(t, readFile(t, f.mgr.UnitPath()), "ExecStartPre")
}

// New copies the host too, so the unit stays where it was installed.
func TestNewCopiesTheHost(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{servicekit.Linux, servicekit.Darwin} {
		f := newFixture(t, goos, notes)
		unit, runtimeDir := f.mgr.UnitPath(), f.mgr.RuntimeDir()
		*f.host = servicekit.Host{OS: goos, Home: "/other", UID: 1, ConfigHome: "/other/config", RuntimeRoot: "/other/run"}
		assert.Equal(t, unit, f.mgr.UnitPath())
		assert.Equal(t, runtimeDir, f.mgr.RuntimeDir())
	}
}
