package state

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileErrors(t *testing.T) {
	t.Run("PLAT-009/without home directory nothing is read or written", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("XDG_STATE_HOME", "")
		if _, err := Load(); !errors.Is(err, ErrNoHome) {
			t.Errorf("Load() error = %v", err)
		}
		if err := Save(State{}); !errors.Is(err, ErrNoHome) {
			t.Errorf("Save() error = %v", err)
		}
		if _, err := LoadSettings(); !errors.Is(err, ErrNoHome) {
			t.Errorf("LoadSettings() error = %v", err)
		}
		if err := SaveSettings(DefaultSettings()); !errors.Is(err, ErrNoHome) {
			t.Errorf("SaveSettings() error = %v", err)
		}
	})

	t.Run("PLAT-009/unreadable, invalid and unwritable files are reported", func(t *testing.T) {
		base := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", base)
		t.Setenv("XDG_STATE_HOME", base)
		directory := filepath.Join(base, "alviss")
		// Directories in place of the files cannot be read.
		if err := os.MkdirAll(filepath.Join(directory, fileName), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(directory, settingsFileName), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Error("Load() of a directory succeeded")
		}
		if _, err := LoadSettings(); err == nil {
			t.Error("LoadSettings() of a directory succeeded")
		}
		os.Remove(filepath.Join(directory, fileName))
		os.Remove(filepath.Join(directory, settingsFileName))
		os.WriteFile(filepath.Join(directory, fileName), []byte("{"), 0o600)
		os.WriteFile(filepath.Join(directory, settingsFileName), []byte("{"), 0o600)
		if _, err := Load(); err == nil || !strings.HasPrefix(err.Error(), "state file ") {
			t.Errorf("Load() of invalid JSON error = %v", err)
		}
		if _, err := LoadSettings(); err == nil || !strings.HasPrefix(err.Error(), "settings file ") {
			t.Errorf("LoadSettings() of invalid JSON error = %v", err)
		}
	})

	t.Run("PLAT-009/a file in place of the directory makes saving fail", func(t *testing.T) {
		base := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", base)
		t.Setenv("XDG_STATE_HOME", base)
		if err := os.WriteFile(filepath.Join(base, "alviss"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Save(State{}); err == nil {
			t.Error("Save() succeeded")
		}
		if err := SaveSettings(DefaultSettings()); err == nil {
			t.Error("SaveSettings() succeeded")
		}
	})
}
