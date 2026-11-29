//go:build unix

package store

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// ErrLocked reports a workspace that another process has locked (WS-014).
var ErrLocked = errors.New("the workspace is locked by another process")

// Lock is the exclusive lock of a workspace, held through the file
// <workspace file>.lock (WS-013).
type Lock struct {
	file *os.File
	path string
}

// AcquireLock locks the workspace file at workspacePath. It returns ErrLocked
// if another process holds the lock.
func AcquireLock(workspacePath string) (*Lock, error) {
	path := workspacePath + ".lock"
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		// not testable: flock on an open regular file fails otherwise only
		// on kernel resource exhaustion.
		return nil, err
	}
	if err := file.Truncate(0); err == nil {
		fmt.Fprintf(file, "%d\n", os.Getpid())
	}
	return &Lock{file: file, path: path}, nil
}

// Release removes the lock file and releases the lock.
func (lock *Lock) Release() error {
	removeErr := os.Remove(lock.path)
	unlockErr := syscall.Flock(int(lock.file.Fd()), syscall.LOCK_UN)
	closeErr := lock.file.Close()
	return errors.Join(removeErr, unlockErr, closeErr)
}
