package peer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

type overlapEntry struct {
	recordingCursorEntry
	height control.EdgeHeight
}

func (c *overlapEntry) PrepareEntry(ctx context.Context, edge control.ScreenEdge) error {
	c.height = control.EdgeHeightFromContext(ctx)
	return c.recordingCursorEntry.PrepareEntry(ctx, edge)
}

type overlapReturnSource struct {
	recordingSourceActivation
	height   control.EdgeHeight
	vertical bool
}

func (s *overlapReturnSource) DeactivateProfile(ctx context.Context) {
	s.height, s.vertical = control.EdgeHeightFromContext(ctx), control.VerticalReturnFromContext(ctx)
	s.Deactivate()
}

func TestPartialEdgeLeaseMapsEntryAndMatchedReturnBeforeNativePorts(t *testing.T) {
	o := control.EdgeOverlap{Local: control.EdgeSpan{Start: 15, End: 65}, Remote: control.EdgeSpan{Start: 40, End: 90}}
	incoming := control.NormalizeEdgeHeight(65, 0, 101)
	want := control.NormalizeEdgeHeight(40, 0, 101)
	entry := &overlapEntry{}
	runtime := newLocalRuntime(t)
	writer := &recordingFrameWriter{}
	responder := &LeaseResponder{
		EdgeOverlap: o, Coordinator: testWriteCoordinator(t, writer), Runtime: runtime,
		Authorizer: staticLeaseAuthorizer{leaseID: "lease", accepted: true},
		Peer:       testAuthenticatedPeer(), Entry: entry, Returns: entry,
	}
	request := transport.ControlCommand{Kind: transport.ControlLeaseRequest, SessionID: "session", Epoch: "epoch", Edge: control.ScreenEdgeTop, Height: 5}
	if err := responder.HandleLeaseRequest(t.Context(), request, time.Unix(100, 0)); !errors.Is(err, control.ErrInvalidBoundaryConfig) ||
		len(entry.armed) != 0 || entry.height != 0 {
		t.Fatal("out-of-band request reached a native port", err)
	}
	request.Height = incoming
	if err := responder.HandleLeaseRequest(t.Context(), request, time.Unix(101, 0)); err != nil || entry.height != want || len(entry.armed) != 1 {
		t.Fatal("entry did not map from peer segment", entry.height, want, err)
	}
	active := newOutboundRuntime(t)
	if _, err := active.GrantOutbound(t.Context(), "session-1", "lease-1", "epoch-1", time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	source := &overlapReturnSource{recordingSourceActivation: recordingSourceActivation{active: true}}
	controller, err := NewOutboundController(testWriteCoordinator(t, &recordingFrameWriter{}), active, source)
	if err != nil {
		t.Fatal(err)
	}
	controller.EdgeOverlap, controller.LocalEdge = o, control.ScreenEdgeBottom
	revoke := transport.ControlCommand{Kind: transport.ControlLeaseRevoke, SessionID: "session-1", LeaseID: "lease-1", Epoch: "epoch-1", Height: incoming}
	if err := controller.RevokePeer(t.Context(), revoke); err != nil || source.active || source.height != want || !source.vertical {
		t.Fatal("matched return did not map before restoring native position", source, err)
	}
}
