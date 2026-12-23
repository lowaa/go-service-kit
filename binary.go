package servicekit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// BinaryFinder works out which binary a service should run.
type BinaryFinder struct {
	// Name is the command's name on PATH.
	Name string
	// Executable is os.Executable in production.
	Executable func() (string, error)
	// LookPath is exec.LookPath in production.
	LookPath func(string) (string, error)
	// SameFile reports whether two paths are the same file.
	SameFile func(a, b string) bool
}

// NewBinaryFinder finds the running binary, known as name on PATH.
func NewBinaryFinder(name string) *BinaryFinder {
	return &BinaryFinder{
		Name:       name,
		Executable: os.Executable,
		LookPath:   exec.LookPath,
		SameFile: func(a, b string) bool {
			ai, aerr := os.Stat(a)
			bi, berr := os.Stat(b)
			return aerr == nil && berr == nil && os.SameFile(ai, bi)
		},
	}
}

// Find returns the running binary, preferring the path PATH gives it when
// that is the same file. os.Executable resolves symlinks on Linux, and a
// package manager's symlink (Homebrew's bin/app into a versioned Cellar
// directory) is what keeps the service working across upgrades.
func (f *BinaryFinder) Find() (string, error) {
	exe, err := f.Executable()
	if err != nil {
		return "", err
	}
	if onPath, err := f.LookPath(f.Name); err == nil && filepath.IsAbs(onPath) && f.SameFile(onPath, exe) {
		return onPath, nil
	}
	return exe, nil
}

// CleanPATH makes a shell's PATH fit for Service.Env: it keeps the absolute
// entries, in order, without repeats. The others would resolve against the
// service's working directory, which is how a planted binary gets run; those
// that aren't empty are returned in dropped, to tell the user.
func CleanPATH(v string) (clean string, dropped []string) {
	seen := map[string]bool{}
	var keep []string
	for _, e := range filepath.SplitList(v) {
		if !filepath.IsAbs(e) {
			if e != "" {
				dropped = append(dropped, e)
			}
			continue
		}
		e = filepath.Clean(e)
		if !seen[e] {
			seen[e] = true
			keep = append(keep, e)
		}
	}
	return strings.Join(keep, string(filepath.ListSeparator)), dropped
}
