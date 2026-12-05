package linuxclipboard

import (
	"errors"
	"io"
	"os"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
	"golang.org/x/sys/unix"
)

// This credential applies to clipboard-only RemoteDesktop sessions. Neither
// the input-capture nor the input-injection helper reads this file.
const clipboardRestoreFile = "wayland-clipboard.restore"
const restoreTokenLength = 36

func validClipboardRestoreToken(token string) bool {
	if len(token) != restoreTokenLength {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}

// Restore tokens are single use. Remove the old one before handing it to the
// portal so failures/denials never leave a seemingly valid cached grant.
func takeClipboardRestoreToken(dir *securefs.Directory) (string, error) {
	f, err := dir.Open(clipboardRestoreFile)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := peercredentials.ValidateSecurityFileHandle(f); err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(f, restoreTokenLength+1))
	if err != nil {
		return "", err
	}
	if !validClipboardRestoreToken(string(data)) {
		return "", errors.New("invalid clipboard restore token")
	}
	if err := dir.Remove(clipboardRestoreFile); err != nil {
		return "", err
	}
	if err := unix.Fsync(int(dir.Handle())); err != nil {
		return "", err
	}
	return string(data), nil
}

func saveClipboardRestoreToken(dir *securefs.Directory, token string) error {
	if !validClipboardRestoreToken(token) {
		return errors.New("invalid clipboard restore token")
	}
	f, name, err := dir.CreateTemporary("clipboard-restore", 0o600)
	if err != nil {
		return err
	}
	defer dir.Remove(name)
	// Enforce the intended mode even under a stricter umask.
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	_, writeErr := io.WriteString(f, token)
	if err = errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err = dir.Replace(name, clipboardRestoreFile); err != nil {
		return err
	}
	return unix.Fsync(int(dir.Handle()))
}
