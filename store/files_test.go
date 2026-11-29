package store

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWriteFile(t *testing.T) {
	t.Run("WS-011/the file is replaced without leaving temporary files", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		mustWrite(t, path, "old")
		if err := WriteFile(path, []byte("new"), 0o644); err != nil {
			t.Fatal(err)
		}
		assertContent(t, path, "new")
		assertOnlyFiles(t, filepath.Dir(path), "workspace.json")
	})

	t.Run("WS-011/an interrupted save never leaves a truncated file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		mustWrite(t, path, "complete old content")
		original := writeData
		t.Cleanup(func() { writeData = original })
		writeData = func(file *os.File, data []byte) error {
			file.Write(data[:len(data)/2])
			return errors.New("disk full")
		}
		if err := WriteFile(path, []byte("complete new content"), 0o644); err == nil {
			t.Fatal("WriteFile() succeeded although writing failed")
		}
		assertContent(t, path, "complete old content")
		assertOnlyFiles(t, filepath.Dir(path), "workspace.json")
	})

	t.Run("WS-012/the permissions of the replaced file are preserved", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		mustWrite(t, path, "old")
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := WriteFile(path, []byte("new"), 0o644); err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", info.Mode().Perm())
		}
	})

	t.Run("WS-012/a new file gets the given mode", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "new.json")
		if err := WriteFile(path, []byte("new"), 0o640); err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
			t.Errorf("mode = %v, want 0640", info.Mode().Perm())
		}
	})
}

func TestLock(t *testing.T) {
	t.Run("WS-013/opening a workspace locks it through <workspace file>.lock", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		lock, err := AcquireLock(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path + ".lock"); err != nil {
			t.Errorf("lock file missing: %v", err)
		}
		if err := lock.Release(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("lock file still present after release: %v", err)
		}
	})

	t.Run("WS-014/a second instance cannot lock the workspace", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		first, err := AcquireLock(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := AcquireLock(path); !errors.Is(err, ErrLocked) {
			t.Errorf("second AcquireLock() error = %v, want %v", err, ErrLocked)
		}
		first.Release()
		second, err := AcquireLock(path)
		if err != nil {
			t.Fatalf("AcquireLock() after release error = %v", err)
		}
		second.Release()
	})
}

func TestWatcher(t *testing.T) {
	t.Run("WS-015/modifications by other processes are detected", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		mustWrite(t, path, "original")
		changes := make(chan struct{}, 10)
		watcher := NewWatcher(path, []byte("original"), 10*time.Millisecond, func() { changes <- struct{}{} })
		defer watcher.Stop()
		mustWrite(t, path, "changed elsewhere")
		select {
		case <-changes:
		case <-time.After(5 * time.Second):
			t.Fatal("the external modification was not detected")
		}
	})

	t.Run("WS-015/own saves are not reported", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		mustWrite(t, path, "original")
		var changes atomic.Int32
		watcher := NewWatcher(path, []byte("original"), 5*time.Millisecond, func() { changes.Add(1) })
		watcher.Expect([]byte("saved by us"))
		if err := WriteFile(path, []byte("saved by us"), 0o644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		watcher.Stop()
		if count := changes.Load(); count != 0 {
			t.Errorf("own save reported %d times", count)
		}
	})
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertContent(t *testing.T, path, want string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil || string(content) != want {
		t.Errorf("content = %q, %v, want %q", content, err, want)
	}
}

func assertOnlyFiles(t *testing.T, directory string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(names) {
		var found []string
		for _, entry := range entries {
			found = append(found, entry.Name())
		}
		t.Errorf("directory holds %v, want %v", found, names)
	}
}
