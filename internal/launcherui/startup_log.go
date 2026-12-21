package launcherui

import (
	"errors"
	"os"
)

// Filesystem and decoder errors may contain private paths or configuration keys.
func startupLogReason(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "파일 없음"
	case errors.Is(err, os.ErrPermission):
		return "접근 권한 없음"
	default:
		return "파일을 읽거나 검증할 수 없음"
	}
}
