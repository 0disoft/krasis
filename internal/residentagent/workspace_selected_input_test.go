//go:build linux || windows

package residentagent

import (
	"context"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestWorkspaceSelectionRoutes(t *testing.T) {
	for _, mode := range []string{"roundtrip", "picker", "no-direct", "lost-release", "split", "offline", "wrong-view"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			src, dst, review := selectionFixture(t, ctx)
			d := review.Change.Before
			da, db, dc := src[0].run.Review.LocalDisplay, src[0].run.Review.RemoteDisplay, src[1].run.Review.RemoteDisplay
			a, b, c := d.Local, d.Displays[db].Device, d.Displays[dc].Device
			space := d.Spaces[review.Change.Target]
			space.Members[b] = ""
			for i, g := range space.Grants {
				if mode == "no-direct" && g.Source == a {
					space.Grants[i].Input = false
				}
			}
			space.Grants = append(space.Grants, d.Spaces[d.Active].Grants...)
			space.Grants = append(space.Grants, v1.Grant{Source: b, Target: c, Input: true, Revision: 1})
			space.Routes = map[string]v1.Route{}
			full := control.EdgeSpan{Start: 2, End: 98}
			route := func(from, to string, edge control.ScreenEdge, span control.EdgeSpan) string {
				id := v1.SeedID("route", from+to)
				space.Routes[id] = v1.Route{From: v1.Port{Display: from, Edge: edge, Span: span}, To: v1.Port{Display: to, Edge: edge.Opposite(), Span: full}, Rearm: 64}
				return id
			}
			ab := route(da, db, "RIGHT", control.EdgeSpan{Start: 2, End: 49})
			route(da, dc, "RIGHT", control.EdgeSpan{Start: 51, End: 98})
			ba := route(db, da, "LEFT", full)
			route(dc, da, "TOP", full)
			bc, cb := route(db, dc, "RIGHT", full), route(dc, db, "LEFT", full)
			d.Spaces[review.Change.Target] = space
			var err error
			review.Approved, err = review.Change.Digest()
			if err != nil {
				t.Fatal(err)
			}
			hub := src[0].operations
			offline := mode == "offline"
			apply := func(abort bool) error {
				current := review
				var waiting chan error
				join := func() {
					if waiting != nil {
						if e := <-waiting; e != nil {
							t.Fatal("participant", e)
						}
						waiting = nil
					}
				}
				defer join()
				return hub.SelectWorkspace(ctx, current, func(_ context.Context, id string) (net.Conn, PairRun, error) {
					join()
					if offline && id == b {
						return nil, PairRun{}, v1.ErrDenied
					}
					i := 0
					if id == c {
						i = 1
					}
					l, r := net.Pipe()
					done := make(chan error, 1)
					waiting = done
					go func() { done <- dst[i].operations.AcceptSelection(ctx, r, dst[i].run, current) }()
					return l, src[i].run, nil
				}, abort)
			}
			if offline {
				if apply(false) == nil {
					t.Fatal("missing vote")
				}
				if _, e := pairState(t, src[0]).Selection.Current(); e == nil {
					t.Fatal("prepared space was usable")
				}
				offline = false
				if e := apply(true); e != nil {
					t.Fatal(e)
				}
				review.Change.Attempt++
				review.Approved, _ = review.Change.Digest()
			}
			if e := apply(false); e != nil {
				t.Fatal("select", e)
			}
			if e := apply(false); e != nil {
				t.Fatal("duplicate", e)
			}
			active, e := pairState(t, src[0]).Selection.Current()
			if e != nil || active.Revision != 2 {
				t.Fatal(e)
			}
			scope, _ := active.HandoffDigest()
			for i := range src {
				src[i].run.Scope = scope
				dst[i].run.Scope = scope
			}
			if mode == "split" {
				screens := map[string]v1.Screen{}
				for _, id := range []string{a, b, c} {
					screens[id] = v1.Screen{Physical: v1.SeedID("display", id), Stamp: 1, ScaleMilli: 1250, Rect: control.MonitorRect{Width: 1920, Height: 1080}}
				}
				plan, e := active.SelectedSplit(da, "RIGHT", screens)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = plan.Resolve(1919, 540); e == nil {
					t.Fatal("gap")
				}
				for i, id := range []string{b, c} {
					tx, rx := src[i], dst[i]
					digest, _ := plan.Digest()
					tx.run.Split = &SplitRun{Plan: plan, Approved: digest, X: 1919, Y: []int32{100, 900}[i], Screens: func() []v1.Screen { return []v1.Screen{screens[a]} }}
					var entered string
					rx.run.Split = &SplitRun{Plan: plan, Approved: digest, Screens: func() []v1.Screen { return []v1.Screen{screens[id]} }, Enter: func(_ context.Context, p v1.Crossing) error { entered = p.Target; return nil }}
					runPair(t, ctx, tx, rx, "clean")
					if entered != id {
						t.Fatal("wrong target", i)
					}
				}
				plan.Segments[0].Route.From.Span.End--
				altered, _ := plan.Digest()
				if altered == "" || (PairRun{Split: &SplitRun{Plan: plan, Approved: altered}}).matchesSelection(active, a) {
					t.Fatal("substituted split")
				}
				return
			}
			trace := new(handoffTrace)
			height := control.NormalizeEdgeHeight(25, 0, 101)
			events := make(chan HandoffEvent, 6)
			for i, id := range []string{bc, cb, ba} {
				events <- HandoffEvent{Action: control.InputAction{Kind: control.InputKeyDown, Code: uint32(30 + i)}}
				events <- HandoffEvent{Route: id, Height: height}
			}
			close(events)
			if mode == "picker" {
				events = make(chan HandoffEvent)
			}
			makeHop := func(local, id string) *HandoffRun {
				view, e := active.InputView(local)
				if e != nil {
					t.Fatal(e)
				}
				if mode == "wrong-view" {
					delete(view.Spaces[view.Active].Routes, cb)
				}
				digest, e := view.HandoffDigest()
				if e != nil {
					t.Fatal(e)
				}
				return &HandoffRun{Plan: view, Source: a, Approved: digest, Route: id, Height: height, Check: ctx.Err}
			}
			var ends []chan error
			open := func(i int, id string) net.Conn {
				l, r := net.Pipe()
				n := dst[i]
				name := []string{"B", "C"}[i]
				port := handoffPort{name: name, trace: trace}
				if mode == "lost-release" {
					port.drop = r
				}
				n.run.Port = port
				n.run.Handoff = makeHop([]string{b, c}[i], id)
				n.run.Handoff.Enter = func(_ context.Context, p v1.Port, _ control.EdgeHeight) error {
					if p != space.Routes[id].To {
						return v1.ErrDenied
					}
					trace.record(name)
					return nil
				}
				done := make(chan error, 1)
				ends = append(ends, done)
				go func() { done <- n.operations.RunWorkspacePair(ctx, r, n.run) }()
				return l
			}
			tx := src[0].run
			tx.Sending = true
			tx.Handoff = makeHop(a, ab)
			tx.Handoff.Events = events
			tx.Handoff.Dial = func(_ context.Context, id string) (net.Conn, v1.PairReview, error) {
				if id == c {
					return open(1, bc), src[1].run.Review, nil
				}
				if id == b {
					return open(0, cb), src[0].run.Review, nil
				}
				return nil, v1.PairReview{}, v1.ErrDenied
			}
			if mode == "picker" {
				client := deviceFileTestClient(t, src[0].flowNode)
				first := open(0, ab)
				finished := make(chan error, 1)
				go func() { finished <- hub.RunWorkspacePair(ctx, first, tx) }()
				for i, id := range []string{c, b, a} {
					select {
					case events <- HandoffEvent{Action: control.InputAction{Kind: control.InputKeyDown, Code: uint32(30 + i)}}:
					case e := <-finished:
						t.Fatal("early exit", e)
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
					if id == a {
						close(events)
						break
					}
					pin := active.Devices[id].Key
					peer, ok := hub.updatePeer(pin)
					if !ok {
						t.Fatal("missing destination")
					}
					pick := func() localapi.OperationResult {
						result, e := client.SwitchInput(localapi.WithPeerFingerprint(ctx, pin), peer.Alias)
						if e != nil {
							t.Fatal(e)
						}
						return result
					}
					if r := pick(); r.Status != "COMPLETED" {
						t.Fatal(r)
					}
					status, _ := hub.Status(ctx)
					if status.PeerAlias != peer.Alias {
						t.Fatal("wrong destination")
					}
					if r := pick(); r.Status != "REJECTED" {
						t.Fatal("duplicate switch", r)
					}
				}
				err = <-finished
			} else {
				err = hub.RunWorkspacePair(ctx, open(0, ab), tx)
			}
			good := mode == "picker" || mode == "roundtrip" || mode == "offline"
			for _, end := range ends {
				if e := <-end; e != nil && good {
					t.Fatal("receiver", e)
				}
			}
			want := []string{"B", "B+30", "B-30"}
			if good {
				want = append(want, "C", "C+31", "C-31", "B", "B+32", "B-32")
			}
			if mode == "wrong-view" {
				want = nil
			}
			if ctx.Err() != nil || (err == nil) != good || !slices.Equal(trace.events, want) || !good && len(ends) != 1 {
				t.Fatal(trace.events, len(ends), err, ctx.Err())
			}
			state := pairState(t, src[0])
			if state.Outstanding != (mode == "lost-release") || state.Split.Digest != "" {
				t.Fatal("release fence")
			}
			if mode == "lost-release" {
				runPair(t, ctx, src[1], dst[1], "reject")
				return
			}
			if good {
				review.Change = v1.Selection{Before: active, Target: d.Active, Attempt: review.Change.Attempt + 1}
				review.Approved, _ = review.Change.Digest()
				if e := apply(false); e != nil {
					t.Fatal("reverse", e)
				}
				back, e := pairState(t, src[0]).Selection.Current()
				if e != nil || back.Active != d.Active || back.Revision != 3 {
					t.Fatal("reverse revision", e)
				}
				runPair(t, ctx, src[1], dst[1], "reject")
			}
		})
	}
}
