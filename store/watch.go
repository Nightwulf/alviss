package store

import (
	"crypto/sha256"
	"os"
	"sync"
	"time"
)

// Watcher detects modifications of a file by other processes (WS-015).
type Watcher struct {
	path     string
	onChange func()
	mutex    sync.Mutex
	expected [sha256.Size]byte
	stamp    fileStamp
	stop     chan struct{}
	done     chan struct{}
}

type fileStamp struct {
	size    int64
	modTime time.Time
}

// NewWatcher checks the file at path every interval and calls onChange from
// its goroutine when it no longer holds content.
func NewWatcher(path string, content []byte, interval time.Duration, onChange func()) *Watcher {
	watcher := &Watcher{
		path:     path,
		onChange: onChange,
		expected: sha256.Sum256(content),
		stamp:    stampOf(path),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}
	go watcher.run(interval)
	return watcher
}

// Expect announces content that this process is about to write.
func (watcher *Watcher) Expect(content []byte) {
	watcher.mutex.Lock()
	defer watcher.mutex.Unlock()
	watcher.expected = sha256.Sum256(content)
}

// Stop ends watching and waits until the watcher has stopped.
func (watcher *Watcher) Stop() {
	close(watcher.stop)
	<-watcher.done
}

func (watcher *Watcher) run(interval time.Duration) {
	defer close(watcher.done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-watcher.stop:
			return
		case <-ticker.C:
			if watcher.check() {
				watcher.onChange()
			}
		}
	}
}

// check reports whether the file changed unexpectedly.
func (watcher *Watcher) check() bool {
	stamp := stampOf(watcher.path)
	if stamp == watcher.stamp {
		return false
	}
	content, err := os.ReadFile(watcher.path)
	if err != nil {
		return false
	}
	watcher.stamp = stamp
	sum := sha256.Sum256(content)
	watcher.mutex.Lock()
	defer watcher.mutex.Unlock()
	if sum == watcher.expected {
		return false
	}
	watcher.expected = sum
	return true
}

func stampOf(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{size: info.Size(), modTime: info.ModTime()}
}
