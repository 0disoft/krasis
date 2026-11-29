package inputworker

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"testing"
)

func TestReadyTraceRecordsBlockedReadBeforeTimeout(t *testing.T) {
	var events []readyTraceEvent
	end := beginReadyTrace(func(event readyTraceEvent) {
		events = append(events, event)
	}, readyWorkerPipe, "service-worker-ready-read", 42)
	if len(events) != 1 || events[0] != (readyTraceEvent{
		pipe: readyWorkerPipe, stage: "service-worker-ready-read", peerPID: 42, outcome: "begin",
	}) {
		t.Fatalf("events before read returns: %+v", events)
	}
	end(errors.Join(ErrProtocol, os.ErrDeadlineExceeded))
	if len(events) != 2 || events[1].pipe != events[0].pipe || events[1].stage != events[0].stage ||
		events[1].peerPID != 42 || events[1].outcome != "timeout" || events[1].elapsed < 0 {
		t.Fatalf("events after timeout: %+v", events)
	}
}

func TestReadyTraceOutcomeDoesNotExposeErrorText(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, "ok"},
		{errors.Join(ErrAuthority, context.DeadlineExceeded), "timeout"},
		{context.Canceled, "cancelled"},
		{errors.Join(ErrAuthority, ErrStartupRetired), "retired"},
		{io.ErrUnexpectedEOF, "truncated"},
		{net.ErrClosed, "closed"},
		{errors.New("arbitrary private details"), "failed"},
	} {
		if got := readyTraceOutcome(tc.err); got != tc.want {
			t.Errorf("outcome = %q, want %q", got, tc.want)
		}
	}
}
