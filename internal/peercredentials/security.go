package peercredentials

import (
	"errors"

	"github.com/0disoft/krasis/internal/securefs"
)

var ErrInsecurePrivateKey = errors.New("security file policy is not satisfied")

// OpenProtectedDirectory validates the exact handle later used for child I/O.
func OpenProtectedDirectory(path string, readOnly bool) (*securefs.Directory, error) {
	open := securefs.OpenDirectory
	if readOnly {
		open = securefs.OpenReadDirectory
	}
	directory, err := open(path)
	if err != nil {
		return nil, err
	}
	if err := ValidateSecurityDirectoryHandle(directory.Handle()); err != nil {
		return nil, errors.Join(err, directory.Close())
	}
	return directory, nil
}

// WriteProtectedTemporary calls promote only after protecting, writing, syncing
// and closing the file. The caller chooses replacement or no-clobber promotion.
func WriteProtectedTemporary(directory *securefs.Directory, prefix string, data []byte, promote func(string) error) error {
	temporary, name, err := directory.CreateTemporary(prefix, 0o600)
	if err != nil {
		return err
	}
	defer directory.Remove(name)
	if err := ProtectSecurityFileHandle(temporary); err != nil {
		_ = temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return promote(name)
}
