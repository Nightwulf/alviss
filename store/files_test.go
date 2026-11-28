package store

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWriteFile(test *testing.T) {
	test.Run("WS-011/the file is replaced without leaving temporary files", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "workspace.json")
		mustWrite(test, path, "old")
		if err := WriteFile(path, []byte("new"), 0o644); err != nil {
			test.Fatal(err)
		}
		assertContent(test, path, "new")
		assertOnlyFiles(test, filepath.Dir(path), "workspace.json")
	})

	test.Run("WS-011/an interrupted save never leaves a truncated file", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "workspace.json")
		mustWrite(test, path, "complete old content")
		original := writeData
		test.Cleanup(func() { writeData = original })
		writeData = func(file *os.File, data []byte) error {
			file.Write(data[:len(data)/2])
			return errors.New("disk full")
		}
		if err := WriteFile(path, []byte("complete new content"), 0o644); err == nil {
			test.Fatal("WriteFile() succeeded although writing failed")
		}
		assertContent(test, path, "complete old content")
		assertOnlyFiles(test, filepath.Dir(path), "workspace.json")
	})

	test.Run("WS-012/the permissions of the replaced file are preserved", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "workspace.json")
		mustWrite(test, path, "old")
		if err := os.Chmod(path, 0o600); err != nil {
			test.Fatal(err)
		}
		if err := WriteFile(path, []byte("new"), 0o644); err != nil {
			test.Fatal(err)
		}
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			test.Errorf("mode = %v, want 0600", info.Mode().Perm())
		}
	})

	test.Run("WS-012/a new file gets the given mode", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "new.json")
		if err := WriteFile(path, []byte("new"), 0o640); err != nil {
			test.Fatal(err)
		}
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
			test.Errorf("mode = %v, want 0640", info.Mode().Perm())
		}
	})
}

func TestLock(test *testing.T) {
	test.Run("WS-013/opening a workspace locks it through <workspace file>.lock", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "workspace.json")
		lock, err := AcquireLock(path)
		if err != nil {
			test.Fatal(err)
		}
		if _, err := os.Stat(path + ".lock"); err != nil {
			test.Errorf("lock file missing: %v", err)
		}
		if err := lock.Release(); err != nil {
			test.Fatal(err)
		}
		if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
			test.Errorf("lock file still present after release: %v", err)
		}
	})

	test.Run("WS-014/a second instance cannot lock the workspace", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "workspace.json")
		first, err := AcquireLock(path)
		if err != nil {
			test.Fatal(err)
		}
		if _, err := AcquireLock(path); !errors.Is(err, ErrLocked) {
			test.Errorf("second AcquireLock() error = %v, want %v", err, ErrLocked)
		}
		first.Release()
		second, err := AcquireLock(path)
		if err != nil {
			test.Fatalf("AcquireLock() after release error = %v", err)
		}
		second.Release()
	})
}

func TestWatcher(test *testing.T) {
	test.Run("WS-015/modifications by other processes are detected", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "workspace.json")
		mustWrite(test, path, "original")
		changes := make(chan struct{}, 10)
		watcher := NewWatcher(path, []byte("original"), 10*time.Millisecond, func() { changes <- struct{}{} })
		defer watcher.Stop()
		mustWrite(test, path, "changed elsewhere")
		select {
		case <-changes:
		case <-time.After(5 * time.Second):
			test.Fatal("the external modification was not detected")
		}
	})

	test.Run("WS-015/own saves are not reported", func(test *testing.T) {
		path := filepath.Join(test.TempDir(), "workspace.json")
		mustWrite(test, path, "original")
		var changes atomic.Int32
		watcher := NewWatcher(path, []byte("original"), 5*time.Millisecond, func() { changes.Add(1) })
		watcher.Expect([]byte("saved by us"))
		if err := WriteFile(path, []byte("saved by us"), 0o644); err != nil {
			test.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		watcher.Stop()
		if count := changes.Load(); count != 0 {
			test.Errorf("own save reported %d times", count)
		}
	})
}

func mustWrite(test *testing.T, path, content string) {
	test.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		test.Fatal(err)
	}
}

func assertContent(test *testing.T, path, want string) {
	test.Helper()
	content, err := os.ReadFile(path)
	if err != nil || string(content) != want {
		test.Errorf("content = %q, %v, want %q", content, err, want)
	}
}

func assertOnlyFiles(test *testing.T, directory string, names ...string) {
	test.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		test.Fatal(err)
	}
	if len(entries) != len(names) {
		var found []string
		for _, entry := range entries {
			found = append(found, entry.Name())
		}
		test.Errorf("directory holds %v, want %v", found, names)
	}
}
