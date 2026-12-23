package servicekit_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	servicekit "github.com/lowaa/go-service-kit"
)

func TestBinaryFinderPrefersThePATHNameForTheSameFile(t *testing.T) {
	t.Parallel()
	const cellar, link = "/opt/homebrew/Cellar/acme/1.2/bin/acme", "/opt/homebrew/bin/acme"
	for _, tc := range []struct {
		name   string
		onPath string
		err    error
		same   bool
		want   string
	}{
		{"symlink on PATH", link, nil, true, link},
		{"a different one on PATH", link, nil, false, cellar},
		{"not on PATH", "", errors.New("not found"), true, cellar},
		{"relative PATH hit", "./acme", nil, true, cellar},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := servicekit.NewBinaryFinder("acme")
			f.Executable = func() (string, error) { return cellar, nil }
			f.LookPath = func(name string) (string, error) {
				assert.Equal(t, "acme", name)
				return tc.onPath, tc.err
			}
			f.SameFile = func(string, string) bool { return tc.same }
			got, err := f.Find()
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestBinaryFinderFollowsARealSymlink(t *testing.T) {
	exe, err := os.Executable()
	require.NoError(t, err)
	bin := t.TempDir()
	link := filepath.Join(bin, "acme")
	require.NoError(t, os.Symlink(exe, link))
	t.Setenv("PATH", bin)
	got, err := servicekit.NewBinaryFinder("acme").Find()
	require.NoError(t, err)
	assert.Equal(t, link, got)
}

func TestBinaryFinderNeedsTheRunningBinary(t *testing.T) {
	t.Parallel()
	f := servicekit.NewBinaryFinder("acme")
	f.Executable = func() (string, error) { return "", os.ErrNotExist }
	_, err := f.Find()
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestCleanPATH(t *testing.T) {
	t.Parallel()
	clean, dropped := servicekit.CleanPATH("/usr/bin::.:bin:/usr/bin/:/opt/x")
	assert.Equal(t, "/usr/bin:/opt/x", clean, "relative and repeated entries go, order stays")
	assert.Equal(t, []string{".", "bin"}, dropped)
}
