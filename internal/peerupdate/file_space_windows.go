package peerupdate

import (
	"golang.org/x/sys/windows"
	"path/filepath"
)

func hasFileSpace(handle uintptr, size int64) bool {
	var buf [32768]uint16
	h := windows.Handle(handle)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || n == 0 || n >= uint32(len(buf)) {
		return false
	}
	path := windows.UTF16ToString(buf[:n])
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil {
		return false
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		path = filepath.Dir(path)
	}
	ptr, err := windows.UTF16PtrFromString(path)
	var free uint64
	return err == nil && windows.GetDiskFreeSpaceEx(ptr, &free, nil, nil) == nil && free >= uint64(size+16<<20)
}
