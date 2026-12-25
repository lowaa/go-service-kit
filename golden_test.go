package servicekit_test

import (
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	servicekit "github.com/lowaa/go-service-kit"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/*.golden from the current rendering")

var goldenCases = []struct {
	name, homeName string
	build          build
}{
	{"notes", "ada", notes},
	{"gateway", "ada", gateway},
	{"awkward", awkwardHome, awkward},
}

func TestRenderedFilesMatchGolden(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{servicekit.Linux, servicekit.Darwin} {
		for _, tc := range goldenCases {
			name := goos + "_" + tc.name
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				f := newFixtureAt(t, goos, tc.homeName, tc.build)
				_, err := f.mgr.Install(t.Context())
				require.NoError(t, err)
				got := f.stable(readFile(t, f.mgr.UnitPath()))
				golden := filepath.Join("testdata", name+".golden")
				if *updateGolden {
					require.NoError(t, os.WriteFile(golden, []byte(got), 0o600))
				}
				assert.Equal(t, readFile(t, golden), got, "re-run with -update if the change is intended")
			})
		}
	}
}

// systemd-analyze checks that each unit parses, that ExecStart names an
// executable and that every setting is known. The e2e suite checks what the
// service then gets.
func TestSystemdAnalyzeVerifiesTheUnits(t *testing.T) {
	t.Parallel()
	analyze, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("systemd-analyze not installed")
	}
	for _, tc := range goldenCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixtureAt(t, servicekit.Linux, tc.homeName, tc.build)
			_, err := f.mgr.Install(t.Context())
			require.NoError(t, err)
			cmd := exec.Command(analyze, "--user", "verify", f.mgr.UnitPath())
			// It reads unit directories, so every variable that names one
			// is the test's.
			cmd.Env = []string{
				"PATH=/usr/bin:/bin", "HOME=" + f.home, "XDG_CONFIG_HOME=" + filepath.Join(f.home, ".config"),
				"XDG_DATA_HOME=" + filepath.Join(f.home, "data"), "XDG_RUNTIME_DIR=" + t.TempDir(),
			}
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
			// verify exits 0 on settings it ignores, so any line about the
			// unit is a failure; lines about stock units are not.
			for _, line := range strings.Split(string(out), "\n") {
				assert.NotContains(t, line, f.svc.Name+".service")
			}
		})
	}
}

func TestPlutilLintsThePlists(t *testing.T) {
	t.Parallel()
	plutil, err := exec.LookPath("plutil")
	if err != nil {
		t.Skip("plutil not installed (macOS only)")
	}
	for _, tc := range goldenCases {
		f := newFixtureAt(t, servicekit.Darwin, tc.homeName, tc.build)
		_, err := f.mgr.Install(t.Context())
		require.NoError(t, err)
		out, err := exec.Command(plutil, "-lint", f.mgr.UnitPath()).CombinedOutput()
		require.NoError(t, err, string(out))
	}
}

// The file is read back to what was written, through each format's escapes.
func TestTheInstalledServiceReadsBack(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{servicekit.Linux, servicekit.Darwin} {
		for _, tc := range goldenCases {
			t.Run(goos+"_"+tc.name, func(t *testing.T) {
				t.Parallel()
				f := newFixtureAt(t, goos, tc.homeName, tc.build)
				_, err := f.mgr.InstalledBinary()
				require.ErrorIs(t, err, servicekit.ErrNotInstalled)
				_, err = f.mgr.InstalledEnv()
				require.ErrorIs(t, err, servicekit.ErrNotInstalled)
				_, err = f.mgr.Install(t.Context())
				require.NoError(t, err)

				bin, err := f.mgr.InstalledBinary()
				require.NoError(t, err)
				assert.Equal(t, f.svc.Binary, bin)
				want := map[string]string{}
				for _, e := range f.svc.Env {
					want[e.Name] = e.Value
				}
				env, err := f.mgr.InstalledEnv()
				require.NoError(t, err)
				assert.Equal(t, want, env)
			})
		}
	}
}

// A file someone wrote by hand may not be in the kit's form: that is an
// error, never a wrong answer.
func TestAFileTheKitCannotReadIsAnError(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ goos, file string }{
		"unquoted":          {servicekit.Linux, "[Service]\nExecStart=/bin/x daemon\nEnvironment=A=b\n"},
		"unclosed":          {servicekit.Linux, "[Service]\nExecStart=\"/bin/x\nEnvironment=\"A=b\n"},
		"two in one line":   {servicekit.Linux, "[Service]\nExecStart=\nEnvironment=\"A=b\" \"C=d\"\n"},
		"no equals":         {servicekit.Linux, "[Service]\nEnvironment=\"A\"\n"},
		"not XML":           {servicekit.Darwin, "bplist00"},
		"no dict":           {servicekit.Darwin, "<plist></plist>"},
		"odd values":        {servicekit.Darwin, "<plist><dict><key>EnvironmentVariables</key><dict><key>A</key><true/></dict></dict></plist>"},
		"odd program":       {servicekit.Darwin, "<plist><dict><key>ProgramArguments</key><array><true/></array><key>EnvironmentVariables</key><dict><true/></dict></dict></plist>"},
		"key with no value": {servicekit.Darwin, "<plist><dict><key>EnvironmentVariables</key><dict><key>A</key></dict></dict></plist>"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, tc.goos, notes)
			require.NoError(t, os.MkdirAll(filepath.Dir(f.mgr.UnitPath()), 0o700))
			require.NoError(t, os.WriteFile(f.mgr.UnitPath(), []byte(tc.file), 0o600))
			_, err := f.mgr.InstalledBinary()
			require.Error(t, err)
			_, err = f.mgr.InstalledEnv()
			require.Error(t, err)
		})
	}
}
