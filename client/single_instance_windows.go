//go:build windows

package client

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// kernel32.dll functions for file locking.
var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx = kernel32.NewProc("LockFileEx")
)

// fLock takes an exclusive, non-blocking lock on f using Windows file locking.
func fLock(f *os.File) error {
	// Lock the first byte of the file exclusively.
	var overlapped syscall.Overlapped
	ret, _, _ := procLockFileEx.Call(
		uintptr(f.Fd()),
		2, // LOCKFILE_EXCLUSIVE_LOCK | LOCKFILE_FAIL_IMMEDIATELY
		0, // Reserved
		1, // NumberOfBytesToLockLow
		0, // NumberOfBytesToLockHigh
		uintptr(unsafe.Pointer(&overlapped)),
	)
	if ret == 0 {
		return errors.New("another KaliumDrive instance is already running")
	}
	return nil
}
