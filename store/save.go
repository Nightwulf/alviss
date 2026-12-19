package store

import (
	"os"
	"path/filepath"
)

// writeData writes data to file. Tests replace it to interrupt a save.
var writeData = func(file *os.File, data []byte) error {
	_, err := file.Write(data)
	return err
}

// WriteFile atomically replaces the file at path with data, keeping its
// permissions or using mode (WS-011, WS-012).
func WriteFile(path string, data []byte, mode os.FileMode) error {
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			temporary.Close()
			os.Remove(temporary.Name())
		}
	}()
	if err := writeData(temporary, data); err != nil {
		return err
	}
	if err := temporary.Chmod(mode); err != nil {
		return err
	}
	if err := temporary.Sync(); err != nil {
		// not testable: syncing an open, freshly written file fails only on
		// device errors.
		return err
	}
	if err := temporary.Close(); err != nil {
		// not testable: see above.
		return err
	}
	if err := os.Rename(temporary.Name(), path); err != nil {
		return err
	}
	committed = true
	syncDirectory(directory)
	return nil
}

// syncDirectory flushes the directory entry, ignoring errors.
func syncDirectory(directory string) {
	if handle, err := os.Open(directory); err == nil {
		handle.Sync()
		handle.Close()
	}
}
