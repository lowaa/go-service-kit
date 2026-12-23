package servicekit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// writeFile replaces path atomically, so a failed write never leaves a
// half-written file for the service manager to load.
func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("servicekit: %w", err)
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("servicekit: %w", err)
	}
	_, werr := f.Write(data)
	err = errors.Join(werr, f.Close())
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("servicekit: writing %s: %w", path, err)
	}
	return nil
}

func fileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// requireFile is ErrNotInstalled when path isn't there.
func requireFile(path string) error {
	ok, err := fileExists(path)
	if err != nil {
		return fmt.Errorf("servicekit: %w", err)
	}
	if !ok {
		return fmt.Errorf("%w (no %s)", ErrNotInstalled, path)
	}
	return nil
}

func readInstalled(path string) ([]byte, error) {
	if err := requireFile(path); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path) // #nosec G304 -- the service's own unit or plist
	if err != nil {
		return nil, fmt.Errorf("servicekit: %w", err)
	}
	return raw, nil
}

func removeInstalled(path string) error {
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("servicekit: %w", err)
	}
	return nil
}
