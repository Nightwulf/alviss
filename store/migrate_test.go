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

func TestMigration(test *testing.T) {
	test.Run("WS-019/an older schema version is migrated and the original is kept", func(test *testing.T) {
		withSyntheticMigration(test)
		path := filepath.Join(test.TempDir(), "workspace.json")
		writeTestFile(test, path, versionZero, 0o600)
		loaded, err := ReadFile(path, true)
		if err != nil {
			test.Fatalf("ReadFile() error = %v", err)
		}
		if loaded.Workspace.Name != "Old workspace" || !loaded.Migrated || loaded.MigratedFrom != 0 {
			test.Errorf("workspace = %q, migrated from %d", loaded.Workspace.Name, loaded.MigratedFrom)
		}
		if backup := readTestFile(test, path+".v0.bak"); backup != versionZero || loaded.Backup != path+".v0.bak" {
			test.Errorf("backup %q = %q", loaded.Backup, backup)
		}
		current := readTestFile(test, path)
		if !strings.Contains(current, `"schema_version": 1`) || current != string(loaded.Content) {
			test.Errorf("migrated file = %q", current)
		}
		if info, _ := os.Stat(path + ".v0.bak"); info.Mode().Perm() != 0o600 {
			test.Errorf("backup mode = %v, want the mode of the original", info.Mode().Perm())
		}
	})

	test.Run("WS-019/an existing backup is not overwritten", func(test *testing.T) {
		withSyntheticMigration(test)
		path := filepath.Join(test.TempDir(), "workspace.json")
		writeTestFile(test, path, versionZero, 0o644)
		writeTestFile(test, path+".v0.bak", "earlier backup", 0o644)
		loaded, err := ReadFile(path, true)
		if err != nil {
			test.Fatal(err)
		}
		if loaded.Backup != path+".v0.2.bak" || readTestFile(test, path+".v0.bak") != "earlier backup" {
			test.Errorf("backup = %q", loaded.Backup)
		}
	})

	test.Run("WS-019/without write access the migration happens in memory only", func(test *testing.T) {
		withSyntheticMigration(test)
		path := filepath.Join(test.TempDir(), "workspace.json")
		writeTestFile(test, path, versionZero, 0o644)
		loaded, err := ReadFile(path, false)
		if err != nil {
			test.Fatal(err)
		}
		if loaded.Workspace.Name != "Old workspace" || loaded.Backup != "" || readTestFile(test, path) != versionZero {
			test.Error("a read-only migration changed the file")
		}
		if _, err := os.Stat(path + ".v0.bak"); !errors.Is(err, os.ErrNotExist) {
			test.Error("a read-only migration wrote a backup")
		}
	})

	test.Run("WS-019/a version without migration is refused", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "workspace.json")
		writeTestFile(test, path, versionZero, 0o644)
		if _, err := ReadFile(path, true); !errors.Is(err, ErrUnsupportedVersion) {
			test.Errorf("ReadFile() error = %v, want %v", err, ErrUnsupportedVersion)
		}
		if readTestFile(test, path) != versionZero {
			test.Error("a refused file was changed")
		}
	})

	test.Run("WS-020/a newer schema version is refused", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "workspace.json")
		newer := strings.Replace(versionZero, `"schema_version": 0`, `"schema_version": 2`, 1)
		writeTestFile(test, path, newer, 0o644)
		if _, err := ReadFile(path, true); !errors.Is(err, ErrUnsupportedVersion) {
			test.Errorf("ReadFile() error = %v, want %v", err, ErrUnsupportedVersion)
		}
		if readTestFile(test, path) != newer {
			test.Error("a refused file was changed")
		}
	})

	test.Run("a file of the current version is read unchanged", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "workspace.json")
		golden := string(readGolden(test, "example.json"))
		writeTestFile(test, path, golden, 0o644)
		loaded, err := ReadFile(path, true)
		if err != nil || loaded.Migrated || loaded.Backup != "" || string(loaded.Content) != golden {
			test.Errorf("ReadFile() = %+v, %v", loaded, err)
		}
	})
}

func withSyntheticMigration(test *testing.T) {
	test.Helper()
	migrations[0] = func(document map[string]any) error {
		document["name"] = document["title"]
		delete(document, "title")
		return nil
	}
	test.Cleanup(func() { delete(migrations, 0) })
}

func writeTestFile(test *testing.T, path, content string, mode os.FileMode) {
	test.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		test.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		test.Fatal(err)
	}
}

func readTestFile(test *testing.T, path string) string {
	test.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		test.Fatal(err)
	}
	return string(data)
}
