//go:build linux || windows

package securefs

import (
	"errors"
	"os"
)

func (directory *Directory) CreateTemporary(prefix string, mode os.FileMode) (*os.File, string, error) {
	for attempt := 0; attempt < 16; attempt++ {
		name, err := temporaryName(prefix)
		if err != nil {
			return nil, "", err
		}
		file, err := directory.CreateExclusive(name, mode)
		if err == nil {
			return file, name, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, "", err
		}
	}
	return nil, "", errors.New("secure temporary name collision limit reached")
}
