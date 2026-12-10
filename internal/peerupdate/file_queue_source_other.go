//go:build !linux && !windows

package peerupdate

import "os"

func queuedFileIdentity(*os.File, os.FileInfo) (uint64, uint64) { return 0, 0 }
