package peer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

type checkingWriter struct{ recordingFrameWriter }

func (*checkingWriter) SupportsLinkCheck() bool { return true }

func TestLinkCheckCannotRenewInputOrRetireUpdatedWatch(t *testing.T) {
	r, _ := newInboundRuntime(t)
	w := &checkingWriter{}
	c := testWriteCoordinator(t, w)
	ctl, err := NewReturnController(c, r, &recordingReturnBoundary{})
	if err != nil {
		t.Fatal(err)
	}
	old := r.LeaseWatch()
	if ok, err := r.ObserveHeartbeatAhead(t.Context(), old.SessionID, time.Unix(101, 0), 3*time.Second); err != nil || !ok {
		t.Fatal(ok, err)
	}
	renewed := r.LeaseWatch()
	if ch, err := ctl.CheckSilentInbound(t.Context(), old); err != nil || ch != nil || len(w.frames) != 0 {
		t.Fatal("retired renewed lease", err)
	}
	token := [16]byte{9}
	request := linkFrame(1, token)
	lane := heartbeatReadLane(t.Context(), r, time.Now, time.Second, nil, &inputPressure{})
	if ok, err := lane(request); err != nil || ok {
		t.Fatal("check entered heartbeat lane", err)
	}
	if err := c.handleLinkCheck(t.Context(), request.Payload); err != nil {
		t.Fatal(err)
	}
	if len(w.frames) != 1 || w.frames[0].Payload[2] != 2 || [16]byte(w.frames[0].Payload[4:]) != token {
		t.Fatal("incorrect check response")
	}
	if err := c.handleLinkCheck(t.Context(), w.frames[0].Payload); !errors.Is(err, transport.ErrInvalidHeartbeatPayload) {
		t.Fatal("unexpected reply", err)
	}
	request.Payload[3] = 1
	if err := c.handleLinkCheck(t.Context(), request.Payload); !errors.Is(err, transport.ErrInvalidHeartbeatPayload) {
		t.Fatal("accepted reserved flags", err)
	}
	if got := r.LeaseWatch(); got != renewed || got.State != control.StateInboundActive {
		t.Fatal("transport check changed input authority", got)
	}
}

type failingProbeWriter struct {
	checkingWriter
	probeErr error
}

func (w *failingProbeWriter) WriteFrameContext(ctx context.Context, frame transport.Frame) error {
	if err := w.recordingFrameWriter.WriteFrameContext(ctx, frame); err != nil {
		return err
	}
	if frame.Kind == transport.MessageHeartbeat {
		return w.probeErr
	}
	return nil
}

func TestSilentInboundProbeWriteFailureRetiresLeaseAndRejectsLateReply(t *testing.T) {
	ctx := t.Context()
	r, port := newInboundRuntime(t)
	envelope := control.InputEnvelope{SessionID: "session-1", Epoch: "epoch-1", Sequence: 1}
	if err := r.HandleInputAction(ctx, envelope, control.InputAction{Kind: control.InputKeyDown, Code: 30}); err != nil {
		t.Fatal(err)
	}
	w := &failingProbeWriter{probeErr: errors.New("probe write failed")}
	c := testWriteCoordinator(t, w)
	boundary := &recordingReturnBoundary{}
	ctl, err := NewReturnController(c, r, boundary)
	if err != nil {
		t.Fatal(err)
	}
	reply, err := ctl.CheckSilentInbound(ctx, r.LeaseWatch())
	if reply != nil || !errors.Is(err, w.probeErr) {
		t.Fatalf("expected write failure without a reply waiter: %v, %v", reply, err)
	}
	if len(w.frames) != 2 || w.frames[0].Kind != transport.MessageControl || w.frames[1].Kind != transport.MessageHeartbeat {
		t.Fatalf("expected revoke followed by probe: %+v", w.frames)
	}
	revoke, err := transport.DecodeControlPayload(w.frames[0].Payload)
	if err != nil || revoke.Kind != transport.ControlLeaseRevoke || revoke.SessionID != envelope.SessionID || revoke.LeaseID != "lease-1" || revoke.Epoch != envelope.Epoch {
		t.Fatal(revoke, err)
	}
	if len(boundary.disarmed) != 1 || boundary.disarmed[0] != (control.ReturnIntent{SessionID: envelope.SessionID, Epoch: envelope.Epoch}) {
		t.Fatal("wrong return boundary retired", boundary.disarmed)
	}
	if len(port.presses) != 1 || len(port.releases) != 1 || port.releases[0] != port.presses[0] {
		t.Fatal("held input not released exactly once", port.presses, port.releases)
	}
	// The remote may have received the probe despite a local write error.
	probe := w.frames[1].Payload
	if len(probe) != 20 || probe[2] != 1 {
		t.Fatal("invalid probe", probe)
	}
	late := linkFrame(2, [16]byte(probe[4:]))
	if err := c.handleLinkCheck(ctx, late.Payload); !errors.Is(err, transport.ErrInvalidHeartbeatPayload) {
		t.Fatal("failed probe retained a reply waiter", err)
	}
	if s := r.Snapshot(); s.Control.State != control.StateLocal || s.HasStream || s.PressedCount != 0 {
		t.Fatal("failed probe left an active lease", s)
	}
}
