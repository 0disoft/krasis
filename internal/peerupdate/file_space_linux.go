package peerupdate

import "golang.org/x/sys/unix"

func hasFileSpace(handle uintptr, size int64) bool {
	var fs unix.Statfs_t
	return unix.Fstatfs(int(handle), &fs) == nil && fs.Bsize > 0 && uint64(fs.Bavail) > uint64(size+16<<20)/uint64(fs.Bsize)
}
