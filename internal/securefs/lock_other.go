//go:build !windows

package securefs

import (
	"errors"
	"os"
	"syscall"
)

// TryLockFile takes a nonblocking shared or exclusive lock on an open file.
// The caller must unlock before closing the file.
func TryLockFile(file *os.File, shared bool) (func() error, error) {
	mode := syscall.LOCK_EX
	if shared {
		mode = syscall.LOCK_SH
	}
	if err := syscall.Flock(int(file.Fd()), mode|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLockBusy
		}
		return nil, err
	}
	return func() error { return syscall.Flock(int(file.Fd()), syscall.LOCK_UN) }, nil
}
