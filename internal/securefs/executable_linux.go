package securefs

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// OpenTrustedExecutable pins a sibling image for exec through an inherited fd.
func OpenTrustedExecutable(base, name string) (*os.File, error) {
	dir, err := OpenReadDirectory(base)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	var directory unix.Stat_t
	if err := unix.Fstat(int(dir.Handle()), &directory); err != nil {
		return nil, err
	}
	if directory.Uid != 0 && directory.Uid != uint32(os.Geteuid()) || directory.Mode&0o022 != 0 {
		return nil, errors.New("bundle directory is writable by another user")
	}
	image, err := dir.Open(name)
	if err != nil {
		return nil, err
	}

	var stat unix.Stat_t
	if err := unix.Fstat(int(image.Fd()), &stat); err != nil {
		image.Close()
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Mode&0o111 == 0 || stat.Mode&0o022 != 0 ||
		stat.Uid != 0 && stat.Uid != uint32(os.Geteuid()) {
		image.Close()
		return nil, errors.New("bundle image is not a trusted executable")
	}
	return image, nil
}
