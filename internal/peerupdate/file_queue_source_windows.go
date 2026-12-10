package peerupdate

import (
	"os"

	"golang.org/x/sys/windows"
)

func queuedFileIdentity(file *os.File, _ os.FileInfo) (uint64, uint64) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
		return 0, 0
	}
	return uint64(info.VolumeSerialNumber), uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
}
