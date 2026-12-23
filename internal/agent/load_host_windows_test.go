package agent

import "golang.org/x/sys/windows"

// Give runnable threads a scheduling point between 1 MiB hashing jobs.
// A zero timeout does not reserve idle time. The runner measures actual
// host utilization and rejects every trial below the same 95% floor.
func init() { yieldLoadCPU = func() { windows.SleepEx(0, false) } }
