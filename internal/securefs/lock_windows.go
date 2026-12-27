//go:build windows

package securefs

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

const (
	lockfileFailImmediately = 0x00000001
	lockfileExclusiveLock   = 0x00000002
	errorLockViolation      = syscall.Errno(33)
)

var (
	lockKernel32     = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = lockKernel32.NewProc("LockFileEx")
	procUnlockFileEx = lockKernel32.NewProc("UnlockFileEx")
)

// TryLockFile takes a nonblocking shared or exclusive lock on an open file.
// The caller must unlock before closing the file.
func TryLockFile(file *os.File, shared bool) (func() error, error) {
	var overlapped syscall.Overlapped
	flags := uintptr(lockfileFailImmediately)
	if !shared {
		flags |= lockfileExclusiveLock
	}
	result, _, callErr := procLockFileEx.Call(
		file.Fd(), flags, 0, 1, 0,
		uintptr(unsafe.Pointer(&overlapped)),
	)
	if result == 0 {
		if errors.Is(callErr, errorLockViolation) {
			return nil, ErrLockBusy
		}
		return nil, callErr
	}
	return func() error {
		result, _, callErr := procUnlockFileEx.Call(file.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
		if result == 0 {
			return callErr
		}
		return nil
	}, nil
}
