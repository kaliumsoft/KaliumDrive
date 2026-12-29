//go:build !windows

package client

import (
	"errors"
	"os"
	"syscall"
)

// fLock takes an exclusive, non-blocking lock on f using flock.
// SYS_FLOCK = 9 on Linux amd64/arm64, LOCK_EX = 2, LOCK_NB = 4.
const (
	flockEx  = 2
	flockNb  = 4
	sysFlock = 9
)

func fLock(f *os.File) error {
	_, _, errno := syscall.Syscall(sysFlock, f.Fd(), uintptr(flockEx|flockNb), 0)
	if errno != 0 {
		return errors.New("another KaliumDrive instance is already running")
	}
	return nil
}
