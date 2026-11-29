//go:build !windows

package inputworker

func traceReadyPhase(string, string, uint32) func(error) {
	return func(error) {}
}
