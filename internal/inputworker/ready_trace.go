package inputworker

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"time"
)

const (
	readyAgentPipe         = "agent-service"
	readyWorkerPipe        = "service-worker-control"
	readyNativeInputPipe   = "native-input-stdout"
	readyNativeReleasePipe = "native-release-stdout"
)

type readyTraceEvent struct {
	pipe, stage, outcome string
	peerPID              uint32
	elapsed              time.Duration
}

// A begin event is useful on its own when teardown or a stuck operation
// prevents the participant from sending a status frame or returning an error.
func beginReadyTrace(emit func(readyTraceEvent), pipe, stage string, peerPID uint32) func(error) {
	if emit == nil {
		return func(error) {}
	}
	started := time.Now()
	emit(readyTraceEvent{pipe: pipe, stage: stage, peerPID: peerPID, outcome: "begin"})
	return func(err error) {
		emit(readyTraceEvent{pipe: pipe, stage: stage, peerPID: peerPID, outcome: readyTraceOutcome(err), elapsed: time.Since(started)})
	}
}

func readyTraceOutcome(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, ErrStartupRetired):
		return "retired"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "truncated"
	case errors.Is(err, io.EOF), errors.Is(err, net.ErrClosed), errors.Is(err, os.ErrClosed):
		return "closed"
	default:
		return "failed"
	}
}

func nativeReadyPipe(release bool) string {
	if release {
		return readyNativeReleasePipe
	}
	return readyNativeInputPipe
}
