//go:build windows

package inputworker

import (
	"golang.org/x/sys/windows"
)

// Only authenticated, single-lease capture/input children enter this scope.
// Their Go scheduler/query-start dependencies otherwise remain NORMAL even when
// native owners have individually promoted threads. Never apply to the service,
// GUI, network agent, presentation or unauthenticated/prepared-only children.
func sourceCaptureProcessSchedulingScope() func() {
	return leaseWorkerProcessSchedulingScope()
}

func leaseWorkerProcessSchedulingScope() func() {
	return sourceProcessPriorityScope(func() uint32 {
		priority, err := windows.GetPriorityClass(windows.CurrentProcess())
		if err != nil {
			return 0
		}
		return priority
	}, func(priority uint32) bool {
		return windows.SetPriorityClass(windows.CurrentProcess(), priority) == nil
	})
}

func sourceProcessPriorityScope(get func() uint32, set func(uint32) bool) func() {
	return scopedProcessPriority(windows.NORMAL_PRIORITY_CLASS, windows.ABOVE_NORMAL_PRIORITY_CLASS, get, set)
}
