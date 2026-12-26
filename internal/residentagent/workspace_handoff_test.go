//go:build linux || windows

package residentagent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

type handoffTrace struct {
	sync.Mutex
	events []string
}

func (s *handoffTrace) record(event string) {
	s.Lock()
	defer s.Unlock()
	s.events = append(s.events, event)
}

type handoffPort struct {
	observeMoves bool
	name         string
	trace        *handoffTrace
	drop         net.Conn
}

func (p handoffPort) Press(_ context.Context, k control.PressedToken) error {
	p.trace.record(fmt.Sprintf("%s+%d", p.name, k.Code))
	return nil
}
func (p handoffPort) Release(_ context.Context, k control.PressedToken) error {
	p.trace.record(fmt.Sprintf("%s-%d", p.name, k.Code))
	if p.drop != nil && k.Code == 30 {
		p.drop.Close()
	}
	return nil
}
func (p handoffPort) Move(context.Context, int32, int32) error {
	if p.observeMoves {
		p.trace.record(p.name + "-move")
	}
	return nil
}
func (handoffPort) Wheel(context.Context, int32, int32) error { return nil }

func TestHandoffDirect(t *testing.T) {
	for _, mode := range []string{"edges", "edge-no-direct", "edge-mismatch", "roundtrip", "no-direct", "lost-release", "refuse", "disable", "wrong-display", "partial-dial"} {
		t.Run(mode, func(t *testing.T) {
			edges := mode == "edge-no-direct" || mode == "edges" || mode == "edge-mismatch"
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			src, dst := handoffNodes(t, ctx)
			runPair(t, ctx, src[0], dst[0], "clean")
			primary := pairState(t, src[0])
			doc := primary.Document.Clone()
			a, b := doc.Local, doc.Other()
			cert, err := dst[1].pairing.identities.OpenTransport(transport.AuthenticatedPeerConnector, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			key, err := transport.ProductKeyFingerprint(cert.Leaf)
			if err != nil {
				t.Fatal(err)
			}
			c := v1.SeedID("role", key)
			doc.Devices[c] = v1.Device{Key: src[1].run.Review.Peer, Generation: 1}
			da, db, dc := src[0].run.Review.LocalDisplay, src[0].run.Review.RemoteDisplay, src[1].run.Review.RemoteDisplay
			doc.Displays[dc] = v1.Display{Device: c, Confirmed: true}
			space := doc.Spaces[doc.Active]
			space.Members[c] = ""
			space.Grants = append(space.Grants, v1.Grant{Source: b, Target: c, Input: true, Revision: 1})
			if mode != "no-direct" && mode != "edge-no-direct" {
				space.Grants = append(space.Grants, v1.Grant{Source: a, Target: c, Input: true, Revision: 1})
			}
			route := func(from, to string, edge control.ScreenEdge) string {
				id := v1.SeedID("route", from+to)
				span := control.EdgeSpan{Start: 2, End: 98}
				space.Routes[id] = v1.Route{From: v1.Port{Display: from, Edge: edge, Span: span}, To: v1.Port{Display: to, Edge: edge.Opposite(), Span: span}, Rearm: 64}
				return id
			}
			space.Routes = map[string]v1.Route{}
			ab, bc := route(da, db, control.ScreenEdgeRight), route(db, dc, control.ScreenEdgeRight)
			cb, ba := route(dc, db, control.ScreenEdgeLeft), route(db, da, control.ScreenEdgeLeft)
			if edges {
				r := space.Routes[bc]
				r.To.Span = control.EdgeSpan{Start: 10, End: 70}
				space.Routes[bc] = r
			}
			doc.Spaces[doc.Active] = space
			digest, err := doc.HandoffDigest()
			if err != nil {
				t.Fatal(err)
			}
			trace := new(handoffTrace)
			height := control.NormalizeEdgeHeight(50, 0, 101)
			ch := make(chan HandoffEvent, 24)
			press := func(k control.InputActionKind, code uint32) {
				ch <- HandoffEvent{Action: control.InputAction{Kind: k, Code: code}}
			}
			cross := func(id string) { ch <- HandoffEvent{Route: id, Height: height} }
			if edges {
				ch <- HandoffEvent{Action: control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}}
				press(control.InputKeyDown, 32)
				press(control.InputKeyUp, 32)
				for _, id := range []string{bc, cb, ba} {
					for _, x := range []int32{7, -5, 3} {
						ch <- HandoffEvent{Action: control.InputAction{Kind: control.InputPointerMove, DeltaX: x}}
					}
					ch <- HandoffEvent{Route: id, Height: height, ObservedAt: time.Now()}
					if id != ba {
						press(control.InputButtonDown, 1)
						press(control.InputButtonUp, 1)
					}
				}
			} else {
				press(control.InputKeyDown, 30)
				press(control.InputButtonDown, 1)
				if mode != "disable" {
					if mode == "wrong-display" {
						cross(cb)
					} else {
						cross(bc)
					}
					press(control.InputKeyDown, 30)
					press(control.InputKeyUp, 30)
					press(control.InputButtonUp, 1)
					press(control.InputKeyDown, 31)
					cross(cb)
					press(control.InputKeyDown, 30)
					cross(ba)
					press(control.InputKeyDown, 32)
				}
			}
			close(ch)
			check := func() error { return ctx.Err() }
			var finishes []chan error
			open := func(i int, id string) net.Conn {
				left, right := net.Pipe()
				n := dst[i]
				name := []string{"B", "C"}[i]
				plan := doc.Clone()
				plan.Local = []string{b, c}[i]
				port := handoffPort{name: name, trace: trace, observeMoves: edges}
				if mode == "lost-release" && len(finishes) == 0 {
					port.drop = right
				}
				n.run.Port = port
				n.run.Handoff = &HandoffRun{ConfirmEdges: edges, ReadBoundary: func(_ context.Context, port v1.Port) (control.EdgeHeight, error) {
					if port.Display != space.Routes[id].To.Display {
						return 0, v1.ErrDenied
					}
					trace.record(name + "-edge")
					if mode == "edge-mismatch" {
						return height + 1, nil
					}
					return height, nil
				}, Plan: plan, Source: a, Approved: digest, Route: id, Check: check, Enter: func(_ context.Context, p v1.Port, h control.EdgeHeight) error {
					wantHeight := height
					if edges && id == bc {
						// Convert the 2–98% segment into 10–70%. The two
						// rounded span endpoints give 26216 on the wire.
						wantHeight = 26216
						if y, e := h.Coordinate(0, 1441); e != nil || y != 576 {
							return v1.ErrInvalid
						}
					}
					if p != space.Routes[id].To || h != wantHeight {
						return v1.ErrInvalid
					}
					if mode == "refuse" && i == 1 {
						return v1.ErrDenied
					}
					trace.record(name)
					return nil
				}}
				done := make(chan error, 1)
				finishes = append(finishes, done)
				go func() { done <- n.operations.RunWorkspacePair(ctx, right, n.run) }()
				return left
			}
			var remoteDial net.Conn
			dialErr := errors.New("dial failed after opening connection")
			tx := src[0]
			tx.run.Sending = true
			tx.run.Handoff = &HandoffRun{ConfirmEdges: edges, Enter: func(_ context.Context, port v1.Port, h control.EdgeHeight) error {
				if port.Display != da || h != height {
					return v1.ErrDenied
				}
				trace.record("A")
				return nil
			}, Plan: doc, Source: a, Approved: digest, Route: ab, Height: height, Check: check, Events: ch, Dial: func(_ context.Context, id string) (net.Conn, v1.PairReview, error) {
				if id == c {
					if mode == "partial-dial" {
						local, remote := net.Pipe()
						t.Cleanup(func() { local.Close(); remote.Close() })
						remoteDial = remote
						return local, v1.PairReview{}, dialErr
					}
					return open(1, bc), src[1].run.Review, nil
				}
				if id == b {
					return open(0, cb), src[0].run.Review, nil
				}
				return nil, v1.PairReview{}, v1.ErrDenied
			}}
			err = tx.operations.RunWorkspacePair(ctx, open(0, ab), tx.run)
			if mode == "partial-dial" {
				if remoteDial == nil || !errors.Is(err, dialErr) {
					t.Fatal("missing dial error", err)
				}
				if e := remoteDial.SetReadDeadline(time.Now().Add(time.Second)); e != nil && !errors.Is(e, io.ErrClosedPipe) {
					t.Fatal(e)
				}
				if _, e := remoteDial.Read(make([]byte, 1)); !errors.Is(e, io.EOF) {
					t.Errorf("expected closed handoff connection, got %v", e)
				}
			}
			good := mode == "edges" || mode == "roundtrip" || mode == "disable"
			if (err == nil) != good {
				t.Errorf("sender: %v", err)
			}
			for i, done := range finishes {
				e := <-done
				if e != nil && !(mode == "refuse" && i == 1 || mode == "lost-release") {
					t.Errorf("receiver %d: %v", i, e)
				}
			}
			want := []string{"B", "B+30", "B+1", "B-1", "B-30"}
			count := 1
			if mode == "roundtrip" {
				want = append(want, "C", "C+31", "C-31", "B", "B+30", "B-30")
				count = 3
			}
			if edges {
				want = []string{"B", "B-move", "B+32", "B-32"}
				if mode != "edge-no-direct" {
					want = append(want, "B-edge")
				}
				if mode == "edges" {
					count = 3
					want = append(want, "C", "C+1", "C-1", "C-edge", "B", "B+1", "B-1", "B-edge", "A")
				}
			}
			if mode == "refuse" {
				count = 2
			}
			if len(finishes) != count || !slices.Equal(trace.events, want) || ctx.Err() != nil {
				t.Fatal(trace.events, len(finishes), ctx.Err())
			}
			now := pairState(t, src[0])
			if now.Digest != primary.Digest || now.Outstanding != (mode == "lost-release") {
				t.Fatal("incorrect release fence")
			}
			if !now.Outstanding {
				runPair(t, ctx, src[0], dst[0], "clean")
			} else {
				runPair(t, ctx, src[0], dst[0], "reject")
				if !pairState(t, src[0]).Outstanding {
					t.Fatal("bypassed release fence")
				}
				// Reconcile only with the previous receiver, without replaying
				// any input queued for C during the failed transition.
				retry := make(chan HandoffEvent)
				close(retry)
				tx.run.Handoff.Events = retry
				e := tx.operations.RunWorkspacePair(ctx, open(0, ab), tx.run)
				remote := <-finishes[1]
				if e != nil || remote != nil || pairState(t, src[0]).Outstanding || !slices.Equal(trace.events, append(want, "B")) {
					t.Fatal("release reconciliation", e, remote, trace.events)
				}
				runPair(t, ctx, src[0], dst[0], "clean")
			}
		})
	}
}
