//go:build !linux && !windows

package peerupdate

func hasFileSpace(uintptr, int64) bool { return false }
