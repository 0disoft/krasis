package peer

import (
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
