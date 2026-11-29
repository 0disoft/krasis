//go:build windows

package inputworker

// An empty trace keeps non-native installation callers off the READY provider.
// Stage names are fixed labels, independent of the files or digests examined.
type installationTrace struct {
	start  func(string) func(error)
	prefix string
}

func nativeInstallationTrace(pipe string) installationTrace {
	if enabledReadyTraceProvider() == nil {
		return installationTrace{}
	}
	return installationTrace{
		start:  func(stage string) func(error) { return traceReadyPhase(pipe, stage, 0) },
		prefix: "native-installation",
	}
}

func (trace installationTrace) at(stage string) installationTrace {
	if trace.start == nil {
		return trace
	}
	if trace.prefix != "" {
		stage = trace.prefix + "-" + stage
	}
	trace.prefix = stage
	return trace
}

func (trace installationTrace) begin() func(error) {
	if trace.start == nil {
		return func(error) {}
	}
	return trace.start(trace.prefix)
}
