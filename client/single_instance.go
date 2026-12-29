package client

import (
	"os"
	"path/filepath"
	"time"
)

// singleInstanceLock ensures only one KaliumDrive process runs at a time,
// regardless of the executable name. It uses an OS-level file lock in the
// config directory, so two different exe filenames still conflict.
type singleInstanceLock struct {
	file *os.File
	path string
}

// acquireSingleInstanceLock tries to take an exclusive lock on a file in
// the config directory. If another KaliumDrive process already holds the
// lock (even under a different exe name), it returns an error.
//
// A short retry loop is used because on Windows there can be a brief
// moment after a process exits where its file lock hasn't been fully
// released yet. Retrying handles this race gracefully.
func acquireSingleInstanceLock(dir string) (*singleInstanceLock, error) {
	path := filepath.Join(dir, "single_instance.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}

	// Try an exclusive, non-blocking lock, retrying a few times to handle
	// the case where another instance just exited and the OS hasn't fully
	// released its lock yet.
	var lastErr error
	for i := 0; i < 10; i++ {
		err = fLock(f)
		if err == nil {
			return &singleInstanceLock{file: f, path: path}, nil
		}
		lastErr = err
		time.Sleep(100 * time.Millisecond)
	}
	f.Close()
	return nil, lastErr
}

func (l *singleInstanceLock) release() error {
	if l.file != nil {
		err := l.file.Close()
		l.file = nil
		return err
	}
	// Leave the lock file in place; it's harmless and avoids a race where
	// deleting it lets a second process sneak in before the first exits.
	return nil
}
