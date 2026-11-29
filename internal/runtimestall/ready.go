package runtimestall

import (
	"context"
	"runtime/trace"

	"github.com/0disoft/krasis/internal/handoff"
)

// SampleReady reserves one independent snapshot per stage and puts the same
// fixed marker in Go and ETW before the writer can take its snapshot.
func (r *Recorder) SampleReady(ctx context.Context, stage handoff.ReadyStage, emitETW func(string)) {
	if r == nil || ctx.Err() != nil {
		return
	}
	kind, marker := wtsSample, "agent-ready-snapshot-wts"
	switch stage {
	case handoff.ReadyWTS:
	case handoff.ReadyReleasePreInstall:
		kind, marker = releasePreInstallSample, "agent-ready-snapshot-release-preinstall"
	default:
		return
	}
	select {
	case <-r.done:
		return
	default:
	}
	bit := uint32(1) << stage
	if r.readySampled.Or(bit)&bit != 0 {
		return
	}
	trace.Log(ctx, "krasis.input.ready_snapshot", marker)
	emitETW(marker)
	r.request <- kind
}

func (kind snapshotKind) readySavedCode() string {
	switch kind {
	case wtsSample:
		return "runtime_trace_ready_wts_saved"
	case releasePreInstallSample:
		return "runtime_trace_ready_release_preinstall_saved"
	default:
		return ""
	}
}

func (kind snapshotKind) fileName() string {
	switch kind {
	case wtsSample:
		return "runtime-ready-wts.trace"
	case releasePreInstallSample:
		return "runtime-ready-release-preinstall.trace"
	default:
		return FileName
	}
}
