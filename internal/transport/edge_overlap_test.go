package transport

import (
	"errors"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestPartialEdgeTLSRequiresExactComplementAndPreservesLegacyFullEdge(t *testing.T) {
	overlap := control.EdgeOverlap{Local: control.EdgeSpan{Start: 15, End: 65}, Remote: control.EdgeSpan{Start: 40, End: 90}}
	for _, tc := range []struct {
		name          string
		edge, other   control.ScreenEdge
		local, remote control.EdgeOverlap
		ok            bool
	}{
		{"right left", control.ScreenEdgeRight, control.ScreenEdgeLeft, overlap, overlap.Reversed(), true},
		{"bottom top", control.ScreenEdgeBottom, control.ScreenEdgeTop, overlap, overlap.Reversed(), true},
		{"both fields must match", control.ScreenEdgeRight, control.ScreenEdgeLeft, overlap, overlap, false},
		{"wrong edge", control.ScreenEdgeTop, control.ScreenEdgeTop, overlap, overlap.Reversed(), false},
		{"partial against legacy", control.ScreenEdgeLeft, control.ScreenEdgeRight, overlap, control.EdgeOverlap{}, false},
		{"legacy against partial", control.ScreenEdgeRight, control.ScreenEdgeLeft, control.EdgeOverlap{}, overlap, false},
		{"full both", control.ScreenEdgeLeft, control.ScreenEdgeRight, control.EdgeOverlap{}, control.EdgeOverlap{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTLSFixture(t)
			sc, cc := mustServerTLSConfig(t, f.serverIdentity, f.roots), mustClientTLSConfig(t, f.clientIdentity, f.roots, f.serverName)
			EnableCursorHeight(sc)
			EnableCursorHeight(cc)
			if tc.local.Enabled() {
				if err := EnableEdgeOverlap(sc, tc.edge, tc.local, true); err != nil {
					t.Fatal(err)
				}
			}
			if tc.remote.Enabled() {
				if err := EnableEdgeOverlap(cc, tc.other, tc.remote, false); err != nil {
					t.Fatal(err)
				}
			}
			a, b := openTLSPair(t, sc, cc)
			server, client, se, ce := authenticateConnectionPair(t, a, b)
			if !tc.ok {
				if server != nil || client != nil || se == nil || ce == nil {
					t.Fatal("partial connection fell back", se, ce)
				}
				return
			}
			if se != nil || ce != nil || !server.SupportsCursorHeight() || !client.SupportsCursorHeight() || server.overlap != tc.local || client.overlap != tc.remote {
				t.Fatal("negotiated layout differs", se, ce)
			}
			test := func(from, to *PeerConnection, edge control.ScreenEdge, good, outside control.EdgeHeight) {
				t.Helper()
				lease := ControlCommand{Kind: ControlLeaseRequest, SessionID: "s", Epoch: "e", Edge: edge, Height: good}
				if err := from.checkControlLayout(edgeFrame(t, lease), true); err != nil {
					t.Fatal(err)
				}
				if err := to.checkControlLayout(edgeFrame(t, lease), false); err != nil {
					t.Fatal(err)
				}
				if !tc.local.Enabled() {
					return
				}
				revoke := ControlCommand{Kind: ControlLeaseRevoke, SessionID: "s", LeaseID: "l", Epoch: "e", Height: good}
				if err := to.checkControlLayout(edgeFrame(t, revoke), false); err != nil {
					t.Fatal(err)
				}
				revoke.Height = 0 // Planned cleanup and emergency revocation may omit a cursor warp.
				if err := to.checkControlLayout(edgeFrame(t, revoke), false); err != nil {
					t.Fatal(err)
				}
				for _, h := range []control.EdgeHeight{0, outside} {
					wrong := lease
					wrong.Height = h
					if err := to.checkControlLayout(edgeFrame(t, wrong), false); !errors.Is(err, ErrUnsupportedControlPayload) {
						t.Fatal("accepted an unnegotiated position", err)
					}
				}
				lease.Edge = lease.Edge.Opposite()
				if err := to.checkControlLayout(edgeFrame(t, lease), false); !errors.Is(err, ErrUnsupportedControlPayload) {
					t.Fatal("accepted the unnegotiated side", err)
				}
			}
			test(server, client, tc.edge, control.NormalizeEdgeHeight(30, 0, 101), control.NormalizeEdgeHeight(80, 0, 101))
			test(client, server, tc.other, control.NormalizeEdgeHeight(80, 0, 101), control.NormalizeEdgeHeight(30, 0, 101))
		})
	}
}

func edgeFrame(t *testing.T, request ControlCommand) Frame {
	t.Helper()
	data, err := EncodeControlPayload(request)
	if err != nil {
		t.Fatal(err)
	}
	return Frame{Kind: MessageControl, Payload: data}
}
