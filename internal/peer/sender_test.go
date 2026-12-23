package peer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

func TestSourceGenerationIsCheckedAfterWaitingForSessionWriter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		runtime := newOutboundRuntime(t)
		if _, err := runtime.GrantOutbound(ctx, "session-1", "lease-1", "epoch-1", time.Now()); err != nil {
			t.Fatal(err)
		}
		writer := &recordingFrameWriter{}
		coordinator := testWriteCoordinator(t, writer)
		sink, err := NewOutboundActionSink(coordinator, runtime, &recordingCloser{})
		if err != nil {
			t.Fatal(err)
		}
		if err := coordinator.acquire(context.Background(), orderedWrite); err != nil {
			t.Fatal(err)
		}
		current := true
		result := make(chan error, 1)
		action := control.InputAction{Kind: control.InputPointerMove, DeltaX: 2}
		go func() { result <- sink.SendAction(ctx, action, func() bool { return current }) }()
		synctest.Wait()
		// Return and re-enter while the old action is waiting for the writer.
		if _, err := runtime.RevokePeer(ctx, "session-1", "lease-1", "epoch-1"); err != nil {
			t.Fatal(err)
		}
		if _, err := runtime.BeginOutbound(ctx, "session-2", "epoch-2"); err != nil {
			t.Fatal(err)
		}
		if _, err := runtime.GrantOutbound(ctx, "session-2", "lease-2", "epoch-2", time.Now()); err != nil {
			t.Fatal(err)
		}
		current = false
		coordinator.release()
		if err := <-result; !errors.Is(err, ErrStaleSourceAction) {
			t.Fatalf("retired action error = %v", err)
		}
		if len(writer.frames) != 0 {
			t.Fatal("retired action was written to the new session")
		}
		if err := sink.SendAction(ctx, action, func() bool { return true }); err != nil {
			t.Fatal(err)
		}
		envelope, _, err := transport.DecodeInputPayload(writer.frames[0].Payload)
		if err != nil || envelope.SessionID != "session-2" || envelope.Epoch != "epoch-2" || envelope.Sequence != 1 {
			t.Fatalf("new session envelope = %+v, error = %v", envelope, err)
		}
	})
}

func TestBeginOutboundSessionWritesLeaseRequest(t *testing.T) {
	runtime := newLocalRuntime(t)
	writer := &recordingFrameWriter{}
	if err := BeginOutboundSession(context.Background(), testWriteCoordinator(t, writer), runtime, "session-1", "epoch-1", control.ScreenEdgeRight); err != nil {
		t.Fatalf("BeginOutboundSession() error = %v", err)
	}
	command := decodeWrittenControl(t, writer)
	if command.Kind != transport.ControlLeaseRequest || command.SessionID != "session-1" || command.Epoch != "epoch-1" || command.Edge != control.ScreenEdgeRight {
		t.Fatalf("command = %+v", command)
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StatePending {
		t.Fatalf("snapshot = %s", snapshot)
	}
}

func TestOutboundActionSinkWritesThroughRuntimeSequence(t *testing.T) {
	runtime := newOutboundRuntime(t)
	if _, err := runtime.GrantOutbound(context.Background(), "session-1", "lease-1", "epoch-1", time.Unix(100, 0)); err != nil {
		t.Fatalf("GrantOutbound() error = %v", err)
	}
	writer := &recordingFrameWriter{}
	sink, err := NewOutboundActionSink(testWriteCoordinator(t, writer), runtime, &recordingCloser{})
	if err != nil {
		t.Fatalf("NewOutboundActionSink() error = %v", err)
	}
	if err := sink.SendAction(context.Background(), control.InputAction{Kind: control.InputPointerMove, DeltaX: 2}, func() bool { return true }); err != nil {
		t.Fatalf("SendAction() error = %v", err)
	}
	envelope, action, err := transport.DecodeInputPayload(writer.frames[0].Payload)
	if err != nil {
		t.Fatalf("DecodeInputPayload() error = %v", err)
	}
	if envelope.Sequence != 1 || action.DeltaX != 2 {
		t.Fatalf("payload = envelope:%+v action:%+v", envelope, action)
	}
}

func TestOutboundActionSinkFailCleansRuntime(t *testing.T) {
	runtime := newOutboundRuntime(t)
	if _, err := runtime.GrantOutbound(context.Background(), "session-1", "lease-1", "epoch-1", time.Unix(100, 0)); err != nil {
		t.Fatalf("GrantOutbound() error = %v", err)
	}
	sink, err := NewOutboundActionSink(testWriteCoordinator(t, &recordingFrameWriter{}), runtime, &recordingCloser{})
	if err != nil {
		t.Fatalf("NewOutboundActionSink() error = %v", err)
	}
	if err := sink.Fail(context.Background(), errors.New("capture overflow")); err == nil {
		t.Fatal("Fail() error = nil")
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StateLocal {
		t.Fatalf("runtime did not fail safe: %s", snapshot)
	}
}

func TestBeginOutboundSessionWriteFailureCleansRuntime(t *testing.T) {
	runtime := newLocalRuntime(t)
	writer := &recordingFrameWriter{err: errors.New("write failed")}
	if err := BeginOutboundSession(context.Background(), testWriteCoordinator(t, writer), runtime, "session-1", "epoch-1", control.ScreenEdgeRight); err == nil {
		t.Fatal("BeginOutboundSession() error = nil")
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StateLocal || snapshot.HasOutboundStream {
		t.Fatalf("runtime did not fail safe: %s", snapshot)
	}
}

func TestSendInputActionWritesMonotonicEnvelopes(t *testing.T) {
	runtime := newOutboundRuntime(t)
	if _, err := runtime.GrantOutbound(context.Background(), "session-1", "lease-1", "epoch-1", time.Unix(100, 0)); err != nil {
		t.Fatalf("GrantOutbound() error = %v", err)
	}
	writer := &recordingFrameWriter{}
	coordinator := testWriteCoordinator(t, writer)
	for range 2 {
		if err := SendInputAction(context.Background(), coordinator, runtime, control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}); err != nil {
			t.Fatalf("SendInputAction() error = %v", err)
		}
	}
	if len(writer.frames) != 2 {
		t.Fatalf("frame count = %d", len(writer.frames))
	}
	for index, frame := range writer.frames {
		envelope, _, err := transport.DecodeInputPayload(frame.Payload)
		if err != nil {
			t.Fatalf("DecodeInputPayload() error = %v", err)
		}
		if envelope.Sequence != uint64(index+1) {
			t.Fatalf("sequence = %d, want %d", envelope.Sequence, index+1)
		}
	}
}

func TestSendInputActionWriteFailureDoesNotReuseSequence(t *testing.T) {
	runtime := newOutboundRuntime(t)
	if _, err := runtime.GrantOutbound(context.Background(), "session-1", "lease-1", "epoch-1", time.Unix(100, 0)); err != nil {
		t.Fatalf("GrantOutbound() error = %v", err)
	}
	writer := &recordingFrameWriter{err: errors.New("uncertain write")}
	if err := SendInputAction(context.Background(), testWriteCoordinator(t, writer), runtime, control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}); err == nil {
		t.Fatal("SendInputAction() error = nil")
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StateLocal || snapshot.HasOutboundStream {
		t.Fatalf("runtime retained failed sequence: %s", snapshot)
	}
}

func TestLeaseResponderGrantsAuthorizedRequest(t *testing.T) {
	runtime := newLocalRuntime(t)
	writer := &recordingFrameWriter{}
	entry := &recordingCursorEntry{runtime: runtime}
	responder := &LeaseResponder{
		Coordinator: testWriteCoordinator(t, writer),
		Runtime:     runtime,
		Authorizer:  staticLeaseAuthorizer{leaseID: "lease-1", accepted: true},
		Peer:        testAuthenticatedPeer(),
		Entry:       entry,
		Returns:     entry,
	}
	command := transport.ControlCommand{Kind: transport.ControlLeaseRequest, SessionID: "session-1", Epoch: "epoch-1", Edge: control.ScreenEdgeRight}
	if err := responder.HandleLeaseRequest(context.Background(), command, time.Unix(100, 0)); err != nil {
		t.Fatalf("HandleLeaseRequest() error = %v", err)
	}
	grant := decodeWrittenControl(t, writer)
	if grant.Kind != transport.ControlLeaseGrant || grant.LeaseID != "lease-1" {
		t.Fatalf("grant = %+v", grant)
	}
	if len(entry.edges) != 1 || entry.edges[0] != control.ScreenEdgeRight || len(entry.states) != 1 || entry.states[0] != control.StateLocal || len(entry.armed) != 1 || entry.commits != 0 || entry.rollbacks != 0 {
		t.Fatalf("entry = %+v", entry)
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StateInboundPending || !snapshot.HasStream {
		t.Fatalf("snapshot = %s", snapshot)
	}
	commit := transport.ControlCommand{Kind: transport.ControlLeaseCommit, SessionID: "session-1", LeaseID: "lease-1", Epoch: "epoch-1"}
	if err := responder.HandleLeaseCommit(context.Background(), commit, time.Unix(101, 0)); err != nil {
		t.Fatalf("HandleLeaseCommit() error = %v", err)
	}
	if entry.commits != 1 || entry.rollbacks != 0 {
		t.Fatalf("committed entry = %+v", entry)
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StateInboundActive || !snapshot.HasStream {
		t.Fatalf("committed snapshot = %s", snapshot)
	}
}

func TestLeaseResponderRejectsWithoutActivatingRuntime(t *testing.T) {
	runtime := newLocalRuntime(t)
	writer := &recordingFrameWriter{}
	entry := &recordingCursorEntry{}
	responder := &LeaseResponder{
		Coordinator: testWriteCoordinator(t, writer),
		Runtime:     runtime,
		Authorizer:  staticLeaseAuthorizer{},
		Peer:        testAuthenticatedPeer(),
		Entry:       entry,
		Returns:     entry,
	}
	command := transport.ControlCommand{Kind: transport.ControlLeaseRequest, SessionID: "session-1", Epoch: "epoch-1", Edge: control.ScreenEdgeRight}
	if err := responder.HandleLeaseRequest(context.Background(), command, time.Unix(100, 0)); err != nil {
		t.Fatalf("HandleLeaseRequest() error = %v", err)
	}
	if reject := decodeWrittenControl(t, writer); reject.Kind != transport.ControlLeaseReject {
		t.Fatalf("reject = %+v", reject)
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StateLocal {
		t.Fatalf("snapshot = %s", snapshot)
	}
	if len(entry.edges) != 0 {
		t.Fatalf("rejected request moved cursor: %+v", entry.edges)
	}
}

func TestLeaseResponderRejectsBusyWithoutChangingExistingLease(t *testing.T) {
	runtime := newLocalRuntime(t)
	if _, err := runtime.BeginOutbound(context.Background(), "existing", "existing-epoch"); err != nil {
		t.Fatal(err)
	}
	before := runtime.Snapshot()
	writer := &recordingFrameWriter{}
	entry := &recordingCursorEntry{}
	responder := &LeaseResponder{Coordinator: testWriteCoordinator(t, writer), Runtime: runtime,
		Authorizer: staticLeaseAuthorizer{err: errors.New("busy request must not authorize")}, Peer: testAuthenticatedPeer(), Entry: entry, Returns: entry}
	command := transport.ControlCommand{Kind: transport.ControlLeaseRequest, SessionID: "other", Epoch: "other-epoch", Edge: control.ScreenEdgeRight}
	if err := responder.HandleLeaseRequest(context.Background(), command, time.Now()); err != nil {
		t.Fatal(err)
	}
	reject := decodeWrittenControl(t, writer)
	if reject.Kind != transport.ControlLeaseReject || reject.SessionID != command.SessionID || reject.Epoch != command.Epoch {
		t.Fatalf("wrong rejection: %+v", reject)
	}
	if after := runtime.Snapshot(); after.Control != before.Control {
		t.Fatalf("busy rejection changed owner: %+v", after)
	}
	if len(entry.edges) != 0 || entry.rollbacks != 0 {
		t.Fatal("busy rejection touched cursor")
	}
}

func TestLeaseResponderEntryFailureDoesNotGrantInbound(t *testing.T) {
	runtime := newLocalRuntime(t)
	writer := &recordingFrameWriter{}
	cause := errors.New("cursor placement failed")
	entry := &recordingCursorEntry{err: cause}
	recorder := &controlFlowRecorder{}
	responder := &LeaseResponder{
		Coordinator: testWriteCoordinator(t, writer),
		Runtime:     runtime,
		Authorizer:  staticLeaseAuthorizer{leaseID: "lease-1", accepted: true},
		Peer:        testAuthenticatedPeer(),
		Entry:       entry,
		Returns:     entry,
		Observer:    recorder,
	}
	command := transport.ControlCommand{Kind: transport.ControlLeaseRequest, SessionID: "session-1", Epoch: "epoch-1", Edge: control.ScreenEdgeLeft}
	if err := responder.HandleLeaseRequest(context.Background(), command, time.Unix(100, 0)); !errors.Is(err, cause) {
		t.Fatalf("HandleLeaseRequest() error = %v", err)
	}
	if len(writer.frames) != 0 {
		t.Fatalf("entry failure wrote frames: %+v", writer.frames)
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StateLocal || snapshot.HasStream {
		t.Fatalf("entry failure granted inbound: %s", snapshot)
	}
	if len(entry.armed) != 1 || len(entry.disarmed) != 1 {
		t.Fatalf("entry failure did not rollback return detector: armed=%+v disarmed=%+v", entry.armed, entry.disarmed)
	}
	if entry.commits != 0 || entry.rollbacks != 1 {
		t.Fatalf("entry failure compensation = commits:%d rollbacks:%d", entry.commits, entry.rollbacks)
	}
	if recorder.count(ControlFlowEntryPrepareAttempted) != 1 ||
		recorder.count(ControlFlowEntryPrepared) != 0 ||
		recorder.count(ControlFlowEntryRollbackAttempted) != 1 {
		t.Fatalf("entry failure evidence = %v", recorder.events)
	}
}

func TestLeaseResponderGrantWriteFailureCleansInboundRuntime(t *testing.T) {
	runtime := newLocalRuntime(t)
	entry := &recordingCursorEntry{}
	writer := &recordingFrameWriter{err: errors.New("write failed")}
	responder := &LeaseResponder{
		Coordinator: testWriteCoordinator(t, writer),
		Runtime:     runtime,
		Authorizer:  staticLeaseAuthorizer{leaseID: "lease-1", accepted: true},
		Peer:        testAuthenticatedPeer(),
		Entry:       entry,
		Returns:     entry,
	}
	command := transport.ControlCommand{Kind: transport.ControlLeaseRequest, SessionID: "session-1", Epoch: "epoch-1", Edge: control.ScreenEdgeRight}
	if err := responder.HandleLeaseRequest(context.Background(), command, time.Unix(100, 0)); err == nil {
		t.Fatal("HandleLeaseRequest() error = nil")
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StateLocal || snapshot.HasStream {
		t.Fatalf("runtime did not fail safe: %s", snapshot)
	}
	if len(entry.disarmed) != 1 {
		t.Fatalf("grant write failure did not disarm return detector: %+v", entry.disarmed)
	}
	if entry.commits != 0 || entry.rollbacks != 1 {
		t.Fatalf("grant write failure compensation = commits:%d rollbacks:%d", entry.commits, entry.rollbacks)
	}
}

func TestLeaseResponderGrantRuntimeFailureRollsBackEntry(t *testing.T) {
	runtime, err := application.NewSessionRuntime(failingInboundExecutor{}, &inputPort{})
	if err != nil {
		t.Fatal(err)
	}
	entry := &recordingCursorEntry{}
	writer := &recordingFrameWriter{}
	responder := &LeaseResponder{
		Coordinator: testWriteCoordinator(t, writer),
		Runtime:     runtime,
		Authorizer:  staticLeaseAuthorizer{leaseID: "lease-1", accepted: true},
		Peer:        testAuthenticatedPeer(),
		Entry:       entry,
		Returns:     entry,
	}
	command := transport.ControlCommand{Kind: transport.ControlLeaseRequest, SessionID: "session-1", Epoch: "epoch-1", Edge: control.ScreenEdgeRight}
	if err := responder.HandleLeaseRequest(context.Background(), command, time.Unix(100, 0)); err != nil {
		t.Fatalf("HandleLeaseRequest() error = %v", err)
	}
	commit := transport.ControlCommand{Kind: transport.ControlLeaseCommit, SessionID: "session-1", LeaseID: "lease-1", Epoch: "epoch-1"}
	if err := responder.HandleLeaseCommit(context.Background(), commit, time.Unix(101, 0)); err == nil {
		t.Fatal("HandleLeaseCommit() error = nil")
	}
	if len(writer.frames) != 1 || entry.commits != 0 || entry.rollbacks != 1 || len(entry.disarmed) != 1 {
		t.Fatalf("runtime failure compensation = frames:%d commits:%d rollbacks:%d disarmed:%d", len(writer.frames), entry.commits, entry.rollbacks, len(entry.disarmed))
	}
}

func TestLeaseResponderJoinsCursorRollbackFailure(t *testing.T) {
	runtime := newLocalRuntime(t)
	writeErr := errors.New("write failed")
	rollbackErr := errors.New("cursor rollback failed")
	entry := &recordingCursorEntry{rollbackErr: rollbackErr}
	responder := &LeaseResponder{
		Coordinator: testWriteCoordinator(t, &recordingFrameWriter{err: writeErr}),
		Runtime:     runtime,
		Authorizer:  staticLeaseAuthorizer{leaseID: "lease-1", accepted: true},
		Peer:        testAuthenticatedPeer(),
		Entry:       entry,
		Returns:     entry,
	}
	command := transport.ControlCommand{Kind: transport.ControlLeaseRequest, SessionID: "session-1", Epoch: "epoch-1", Edge: control.ScreenEdgeRight}
	err := responder.HandleLeaseRequest(context.Background(), command, time.Unix(100, 0))
	if !errors.Is(err, writeErr) || !errors.Is(err, rollbackErr) {
		t.Fatalf("HandleLeaseRequest() error = %v", err)
	}
}

func TestLeaseResponderAbortRollsBackPreparedEntry(t *testing.T) {
	runtime := newLocalRuntime(t)
	entry := &recordingCursorEntry{}
	responder := &LeaseResponder{
		Coordinator: testWriteCoordinator(t, &recordingFrameWriter{}),
		Runtime:     runtime, Authorizer: staticLeaseAuthorizer{leaseID: "lease-1", accepted: true},
		Peer: testAuthenticatedPeer(), Entry: entry, Returns: entry,
	}
	request := transport.ControlCommand{
		Kind: transport.ControlLeaseRequest, SessionID: "session-1", Epoch: "epoch-1", Edge: control.ScreenEdgeRight,
	}
	if err := responder.HandleLeaseRequest(context.Background(), request, time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StateInboundPending {
		t.Fatalf("prepared runtime = %s", snapshot)
	}
	abort := transport.ControlCommand{
		Kind: transport.ControlLeaseAbort, SessionID: "session-1", LeaseID: "lease-1", Epoch: "epoch-1",
	}
	if err := responder.HandleLeaseAbort(context.Background(), abort); err != nil {
		t.Fatal(err)
	}
	if snapshot := runtime.Snapshot(); snapshot.Control.State != control.StateLocal || snapshot.HasStream {
		t.Fatalf("aborted runtime = %s", snapshot)
	}
	if entry.commits != 0 || entry.rollbacks != 1 || len(entry.disarmed) != 1 {
		t.Fatalf("aborted entry = %+v", entry)
	}
}

func newLocalRuntime(t *testing.T) *application.SessionRuntime {
	t.Helper()
	runtime, err := application.NewSessionRuntime(effectExecutor{}, &inputPort{})
	if err != nil {
		t.Fatalf("NewSessionRuntime() error = %v", err)
	}
	return runtime
}

func testWriteCoordinator(t *testing.T, writer FrameWriter) *SessionWriteCoordinator {
	t.Helper()
	coordinator, err := NewSessionWriteCoordinator(writer)
	if err != nil {
		t.Fatalf("NewSessionWriteCoordinator() error = %v", err)
	}
	return coordinator
}

func decodeWrittenControl(t *testing.T, writer *recordingFrameWriter) transport.ControlCommand {
	t.Helper()
	if len(writer.frames) != 1 || writer.frames[0].Kind != transport.MessageControl {
		t.Fatalf("frames = %+v", writer.frames)
	}
	command, err := transport.DecodeControlPayload(writer.frames[0].Payload)
	if err != nil {
		t.Fatalf("DecodeControlPayload() error = %v", err)
	}
	return command
}

type recordingFrameWriter struct {
	frames []transport.Frame
	err    error
}

type recordingCloser struct {
	calls int
	err   error
}

func (closer *recordingCloser) Close() error {
	closer.calls++
	return closer.err
}

func (writer *recordingFrameWriter) WriteFrameContext(_ context.Context, frame transport.Frame) error {
	writer.frames = append(writer.frames, frame)
	return writer.err
}

type staticLeaseAuthorizer struct {
	leaseID  string
	accepted bool
	err      error
}

type failingInboundExecutor struct{}

func (failingInboundExecutor) Execute(_ context.Context, effect control.Effect) error {
	if effect == control.EffectBeginInbound {
		return errors.New("begin inbound failed")
	}
	return nil
}

type recordingCursorEntry struct {
	runtime     *application.SessionRuntime
	edges       []control.ScreenEdge
	states      []control.State
	armed       []control.ReturnIntent
	rearmed     []control.ReturnIntent
	disarmed    []control.ReturnIntent
	err         error
	rollbackErr error
	commits     int
	rollbacks   int
}

func (entry *recordingCursorEntry) PrepareEntry(_ context.Context, edge control.ScreenEdge) error {
	entry.edges = append(entry.edges, edge)
	if entry.runtime != nil {
		entry.states = append(entry.states, entry.runtime.Snapshot().Control.State)
	}
	return entry.err
}

func (entry *recordingCursorEntry) CommitEntry() {
	entry.commits++
}

func (entry *recordingCursorEntry) RollbackEntry(context.Context) (application.CursorRollbackOutcome, error) {
	entry.rollbacks++
	if entry.rollbackErr != nil {
		return "", entry.rollbackErr
	}
	return application.CursorRollbackRestored, nil
}

func (entry *recordingCursorEntry) ArmReturn(intent control.ReturnIntent, _ control.ScreenEdge) error {
	entry.armed = append(entry.armed, intent)
	return nil
}

func (entry *recordingCursorEntry) RearmReturn(intent control.ReturnIntent) {
	entry.rearmed = append(entry.rearmed, intent)
}

func (entry *recordingCursorEntry) DisarmReturn(intent control.ReturnIntent) {
	entry.disarmed = append(entry.disarmed, intent)
}

func (authorizer staticLeaseAuthorizer) AuthorizeLease(
	context.Context,
	transport.AuthenticatedPeerContext,
	string,
	string,
	time.Time,
) (string, bool, error) {
	return authorizer.leaseID, authorizer.accepted, authorizer.err
}

func testAuthenticatedPeer() transport.AuthenticatedPeerContext {
	return transport.AuthenticatedPeerContext{
		CertificateSHA256: strings.Repeat("a", 64),
		Role:              transport.AuthenticatedPeerConnector,
	}
}

func TestScaledPointerPreservesSequenceAndLease(t *testing.T) {
	r := newOutboundRuntime(t)
	if _, err := r.GrantOutbound(t.Context(), "session-1", "lease-1", "epoch-1", time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	writer := &recordingFrameWriter{}
	sink, err := NewOutboundActionSink(testWriteCoordinator(t, writer), r, &recordingCloser{})
	if err != nil {
		t.Fatal(err)
	}
	sink.PointerPercent = 50
	move := control.InputAction{Kind: control.InputPointerMove, DeltaX: 1, DeltaY: -1}
	for range 2 {
		if err := sink.SendAction(t.Context(), move, func() bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	if len(writer.frames) != 1 {
		t.Fatal(len(writer.frames))
	}
	env, got, err := transport.DecodeInputPayload(writer.frames[0].Payload)
	if err != nil || env.Sequence != 1 || got != move {
		t.Fatal(env, got, err)
	}
	for _, epoch := range []string{"a", "b"} {
		got = sink.motion.scale(move, control.OutboundStream{SessionID: "one", Epoch: epoch}, 50)
		if got.DeltaX != 0 || got.DeltaY != 0 {
			t.Fatal("fraction crossed lease")
		}
	}
}

func TestScaledPointerPreservesFractionAcrossWheel(t *testing.T) {
	r := newOutboundRuntime(t)
	if _, err := r.GrantOutbound(t.Context(), "session-1", "lease-1", "epoch-1", time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	writer := &recordingFrameWriter{}
	sink, err := NewOutboundActionSink(testWriteCoordinator(t, writer), r, &recordingCloser{})
	if err != nil {
		t.Fatal(err)
	}
	sink.PointerPercent = 50
	move := control.InputAction{Kind: control.InputPointerMove, DeltaX: 1, DeltaY: -1}
	wheel := control.InputAction{Kind: control.InputWheel, DeltaY: 120}
	for _, action := range []control.InputAction{move, wheel, move} {
		if err := sink.SendAction(t.Context(), action, func() bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	if len(writer.frames) != 2 {
		t.Fatalf("expected wheel and accumulated move, got %d frames", len(writer.frames))
	}
	for i, want := range []control.InputAction{wheel, move} {
		env, got, err := transport.DecodeInputPayload(writer.frames[i].Payload)
		if err != nil || env.Sequence != uint64(i+1) || got != want {
			t.Fatalf("frame %d: envelope=%v action=%v error=%v", i, env, got, err)
		}
	}
}

func TestScaledPointerSplitsOversizedMotion(t *testing.T) {
	r := newOutboundRuntime(t)
	if _, err := r.GrantOutbound(t.Context(), "session-1", "lease-1", "epoch-1", time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	writer := &recordingFrameWriter{}
	sink, err := NewOutboundActionSink(testWriteCoordinator(t, writer), r, &recordingCloser{})
	if err != nil {
		t.Fatal(err)
	}
	sink.PointerPercent = 200
	for _, tc := range []struct {
		x, y   int32
		frames int
	}{
		{20000, -3, 2},
		{-control.MaxInputDelta, control.MaxInputDelta, 2},
		{1, -16384, 2},
		{16383, 0, 1},
	} {
		start := len(writer.frames)
		move := control.InputAction{Kind: control.InputPointerMove, DeltaX: tc.x, DeltaY: tc.y}
		if err := sink.SendAction(t.Context(), move, func() bool { return true }); err != nil {
			t.Fatal(err)
		}
		var x, y int32
		for i, frame := range writer.frames[start:] {
			env, got, err := transport.DecodeInputPayload(frame.Payload)
			if err != nil || env.Sequence != uint64(start+i+1) || got.Kind != move.Kind ||
				got.DeltaX < -control.MaxInputDelta || got.DeltaX > control.MaxInputDelta ||
				got.DeltaY < -control.MaxInputDelta || got.DeltaY > control.MaxInputDelta {
				t.Fatal(env, got, err)
			}
			x += got.DeltaX
			y += got.DeltaY
		}
		if x != 2*tc.x || y != 2*tc.y || len(writer.frames)-start != tc.frames {
			t.Fatalf("200%% of (%d,%d) produced (%d,%d) in %d frames", tc.x, tc.y, x, y, len(writer.frames)-start)
		}
	}
}
