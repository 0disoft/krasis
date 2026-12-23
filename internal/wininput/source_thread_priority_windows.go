//go:build windows

package wininput

import "golang.org/x/sys/windows"

var sourceGetThreadPriority = kernel32.NewProc("GetThreadPriority")
var sourceSetThreadPriority = kernel32.NewProc("SetThreadPriority")

func currentSourceThreadPriority() int32 {
	if sourceGetThreadPriority.Find() != nil {
		return sourceInputPriorityUnknown
	}
	value, _, _ := sourceGetThreadPriority.Call(uintptr(windows.CurrentThread()))
	return int32(value)
}

func setSourceThreadPriority(priority int32) bool {
	if sourceSetThreadPriority.Find() != nil {
		return false
	}
	value, _, _ := sourceSetThreadPriority.Call(uintptr(windows.CurrentThread()), uintptr(priority))
	return value != 0
}
