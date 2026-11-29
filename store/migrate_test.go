package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// versionZero is a synthetic workspace of schema version 0, in which the
// workspace name was called "title".
const versionZero = `{"schema_version": 0, "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0AB", "title": "Old workspace", "apis": []}`

func TestMigration(t *testing.T) {
	t.Run("WS-019/an older schema version is migrated and the original is kept", func(t *testing.T) {
		withSyntheticMigration(t)
		path := filepath.Join(t.TempDir(), "workspace.json")
		writeTestFile(t, path, versionZero, 0o600)
		loaded, err := ReadFile(path, true)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if loaded.Workspace.Name != "Old workspace" || !loaded.Migrated || loaded.MigratedFrom != 0 {
			t.Errorf("workspace = %q, migrated from %d", loaded.Workspace.Name, loaded.MigratedFrom)
		}
		if backup := readTestFile(t, path+".v0.bak"); backup != versionZero || loaded.Backup != path+".v0.bak" {
			t.Errorf("backup %q = %q", loaded.Backup, backup)
		}
		current := readTestFile(t, path)
		if !strings.Contains(current, `"schema_version": 1`) || current != string(loaded.Content) {
			t.Errorf("migrated file = %q", current)
		}
		if info, _ := os.Stat(path + ".v0.bak"); info.Mode().Perm() != 0o600 {
			t.Errorf("backup mode = %v, want the mode of the original", info.Mode().Perm())
		}
	})

	t.Run("WS-019/an existing backup is not overwritten", func(t *testing.T) {
		withSyntheticMigration(t)
		path := filepath.Join(t.TempDir(), "workspace.json")
		writeTestFile(t, path, versionZero, 0o644)
		writeTestFile(t, path+".v0.bak", "earlier backup", 0o644)
		loaded, err := ReadFile(path, true)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Backup != path+".v0.2.bak" || readTestFile(t, path+".v0.bak") != "earlier backup" {
			t.Errorf("backup = %q", loaded.Backup)
		}
	})

	t.Run("WS-019/without write access the migration happens in memory only", func(t *testing.T) {
		withSyntheticMigration(t)
		path := filepath.Join(t.TempDir(), "workspace.json")
		writeTestFile(t, path, versionZero, 0o644)
		loaded, err := ReadFile(path, false)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Workspace.Name != "Old workspace" || loaded.Backup != "" || readTestFile(t, path) != versionZero {
			t.Error("a read-only migration changed the file")
		}
		if _, err := os.Stat(path + ".v0.bak"); !errors.Is(err, os.ErrNotExist) {
			t.Error("a read-only migration wrote a backup")
		}
	})

	t.Run("WS-019/a version without migration is refused", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		writeTestFile(t, path, versionZero, 0o644)
		if _, err := ReadFile(path, true); !errors.Is(err, ErrUnsupportedVersion) {
			t.Errorf("ReadFile() error = %v, want %v", err, ErrUnsupportedVersion)
		}
		if readTestFile(t, path) != versionZero {
			t.Error("a refused file was changed")
		}
	})

	t.Run("WS-020/a newer schema version is refused", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		newer := strings.Replace(versionZero, `"schema_version": 0`, `"schema_version": 2`, 1)
		writeTestFile(t, path, newer, 0o644)
		if _, err := ReadFile(path, true); !errors.Is(err, ErrUnsupportedVersion) {
			t.Errorf("ReadFile() error = %v, want %v", err, ErrUnsupportedVersion)
		}
		if readTestFile(t, path) != newer {
			t.Error("a refused file was changed")
		}
	})

	t.Run("a file of the current version is read unchanged", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		golden := string(readGolden(t, "example.json"))
		writeTestFile(t, path, golden, 0o644)
		loaded, err := ReadFile(path, true)
		if err != nil || loaded.Migrated || loaded.Backup != "" || string(loaded.Content) != golden {
			t.Errorf("ReadFile() = %+v, %v", loaded, err)
		}
	})
}

func withSyntheticMigration(t *testing.T) {
	t.Helper()
	migrations[0] = func(document map[string]any) error {
		document["name"] = document["title"]
		delete(document, "title")
		return nil
	}
	t.Cleanup(func() { delete(migrations, 0) })
}

func writeTestFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
