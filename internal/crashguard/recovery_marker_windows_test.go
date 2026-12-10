package crashguard

import (
	"errors"
	"io/fs"
	"testing"

	"golang.org/x/sys/windows"
)

func retryRecoveryMarkerRead(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}

func TestRetryRecoveryMarkerReadOnWindows(t *testing.T) {
	for _, tt := range []struct {
		err   error
		retry bool
	}{
		{fs.ErrNotExist, true},
		{windows.ERROR_SHARING_VIOLATION, true},
		{windows.ERROR_ACCESS_DENIED, false},
		{windows.ERROR_LOCK_VIOLATION, false},
	} {
		wrapped := &fs.PathError{Op: "open", Path: "recovered", Err: tt.err}
		if got := retryRecoveryMarkerRead(wrapped); got != tt.retry {
			t.Errorf("retryRecoveryMarkerRead(%v) = %t, want %t", wrapped, got, tt.retry)
		}
	}
}
