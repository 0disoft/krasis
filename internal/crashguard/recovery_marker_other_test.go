//go:build !windows

package crashguard

import (
	"errors"
	"io/fs"
)

func retryRecoveryMarkerRead(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}
