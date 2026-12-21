//go:build linux || windows

package residentagent

import (
	"context"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestPairSplitThreeAgents(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	source, targets := handoffNodes(t, ctx)
	hub := source[0].flowNode
	runPair(t, ctx, source[0], targets[0], "clean")
	prior := pairState(t, source[0])
	screen := func(name string, w, h int32, scale uint32, rotation uint16) v1.Screen {
		return v1.Screen{Physical: v1.SeedID("physical", name), Stamp: 1, Rect: control.MonitorRect{Width: w, Height: h}, ScaleMilli: scale, Rotation: rotation}
	}
	split := v1.Split{Source: prior.Document.Local, Screen: screen("source", 1920, 1080, 1000, 0)}
	screens := []v1.Screen{screen("b", 1280, 720, 1500, 0), screen("c", 1080, 1920, 1250, 90)}
	p, _, err := hub.operations.importProposal()
	if err != nil {
		t.Fatal(err)
	}
	local, err := hub.pairing.identities.OpenTransport(transport.AuthenticatedPeerListener, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pin, err := transport.AuthenticatedPeerFromCertificate(local.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	lk, err := transport.ProductKeyFingerprint(local.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range source {
		targets[i].run.Operation = n.run.Operation
		peer, err := targets[i].pairing.identities.OpenTransport(transport.AuthenticatedPeerConnector, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		pk, err := transport.ProductKeyFingerprint(peer.Leaf)
		if err != nil {
			t.Fatal(err)
		}
		d, err := p.PairDocument(n.run.Review, pin.CertificateSHA256, lk, pk)
		if err != nil {
			t.Fatal(err)
		}
		part, err := d.SplitSegment(screens[i])
		if err != nil {
			t.Fatal(err)
		}
		original := d.Spaces[d.Active].Routes[v1.SeedID("route", d.Active+d.Local)]
		if part.Route != original {
			t.Fatal("changed original span")
		}
		part.Route.From.Span = []control.EdgeSpan{{Start: 2, End: 49}, {Start: 50, End: 98}}[i]
		split.Segments = append(split.Segments, part)
	}
	split, err = split.Edit(0, split.Segments)
	if err != nil {
		t.Fatal(err)
	}
	approved, _ := split.Digest()
	candidate := SplitRun{Plan: split, Approved: approved, X: 1919, Y: 100, Screens: func() []v1.Screen { return []v1.Screen{split.Screen} }, TargetScreens: func(id string) []v1.Screen {
		if id == split.Segments[0].Target {
			return []v1.Screen{screens[0], screens[0]}
		}
		return []v1.Screen{screens[1]}
	}}
	if _, e := candidate.SelectSplitPeer(); e == nil {
		t.Fatal("ambiguous target admitted")
	}
	candidate.Y = 900
	if id, e := candidate.SelectSplitPeer(); e != nil || id != split.Segments[1].Target {
		t.Fatal("unaffected target blocked", id, e)
	}
	for _, i := range []int{0, 1, 0, 1} {
		top, bottom, _ := split.Segments[i].Route.From.Span.PixelBounds(1080)
		for _, y := range []int32{top, bottom} {
			tx, rx := source[i], targets[i]
			tx.run.Split = &SplitRun{Plan: split, Approved: approved, X: 1919, Y: y, Screens: func() []v1.Screen { return []v1.Screen{split.Screen} }}
			selected, e := tx.run.Split.SelectSplitPeer()
			if e != nil || selected != split.Segments[i].Target {
				t.Fatal(selected, e)
			}
			var entered v1.Crossing
			rx.run.Split = &SplitRun{Plan: split, Approved: approved, Screens: func() []v1.Screen { return []v1.Screen{screens[i]} }, Enter: func(_ context.Context, p v1.Crossing) error { entered = p; return nil }}
			runPair(t, ctx, tx, rx, "clean")
			lo, hi, _ := split.Segments[i].Route.To.Span.PixelBounds(screens[i].Rect.Height)
			if y == bottom {
				lo = hi
			}
			if entered.Target != selected || entered.X != 0 || entered.Y != lo {
				t.Fatal("wrong entry", entered, lo)
			}
			tx.run.Split.Y = []int32{800, 100}[i]
			runPair(t, ctx, tx, rx, "reject")
			tx.run.Split.Y = y
			screens[i].Stamp++
			runPair(t, ctx, tx, rx, "reject")
			screens[i].Stamp--
			rx.run.Split.Approved = v1.SeedID("wrong", "digest")
			runPair(t, ctx, tx, rx, "reject")
		}
	}
	if now := pairState(t, source[0]); now.Digest != prior.Digest || now.Floor <= prior.Floor || now.Outstanding {
		t.Fatal("primary was replaced or not released")
	}
	// A changed plan with valid local approvals still needs matching
	// remote approval. Once both advance, the previous revision is stale.
	tx, rx := source[0], targets[0]
	tx.run.Split = &SplitRun{Plan: split, Approved: approved, X: 1919, Y: 100, Screens: func() []v1.Screen { return []v1.Screen{split.Screen} }}
	rx.run.Split = &SplitRun{Plan: split, Approved: approved, Screens: func() []v1.Screen { return []v1.Screen{screens[0]} }, Enter: func(context.Context, v1.Crossing) error { return nil }}
	newer, e := split.Edit(1, split.Segments)
	if e != nil {
		t.Fatal(e)
	}
	newer.Segments[0].Route.From.Span.End = 48
	newDigest, e := newer.Digest()
	if e != nil {
		t.Fatal(e)
	}
	tx.run.Split.Plan, tx.run.Split.Approved = newer, newDigest
	runPair(t, ctx, tx, rx, "reject")
	rx.run.Split.Plan, rx.run.Split.Approved = newer, newDigest
	runPair(t, ctx, tx, rx, "clean")
	tx.run.Split.Plan, tx.run.Split.Approved = split, approved
	rx.run.Split.Plan, rx.run.Split.Approved = split, approved
	runPair(t, ctx, tx, rx, "reject")
	runPair(t, ctx, source[0], targets[0], "clean")
}

func handoffNodes(t *testing.T, ctx context.Context) ([]pairNode, []pairNode) {
	t.Helper()
	return handoffPeers(t, ctx, false)
}

func handoffPeers(t *testing.T, ctx context.Context, extra bool) ([]pairNode, []pairNode) {
	t.Helper()
	hub, b, c := newFlowNode(t, ctx), newFlowNode(t, ctx), newFlowNode(t, ctx)
	ports := newDeviceFilePorts()
	ports.link(t, hub, b, "hub", "upper", ports.reserve(t).Addr().String())
	ports.link(t, hub, c, "hub", "lower", ports.reserve(t).Addr().String())
	var d flowNode
	if extra {
		d = newFlowNode(t, ctx)
		ports.link(t, hub, d, "hub", "side", ports.reserve(t).Addr().String())
	}
	stage := func(n flowNode) string {
		n.operations.localAppData = t.TempDir()
		check := n.operations.Migration(ctx, v1.Request{Action: "check"})
		staged := n.operations.Migration(ctx, v1.Request{Action: "stage", Plan: check.Plan, Operation: v1.SeedID("stage", check.Plan)})
		if !staged.Staged {
			t.Fatal(check, staged)
		}
		return check.Plan
	}
	plan := stage(hub)
	makeNode := func(n flowNode, alias, local, remote, digest string) pairNode {
		allow := v1.Permissions{Input: true}
		return pairNode{n, PairRun{Stage: 1, Operation: v1.SeedID("operation", digest), Review: v1.PairReview{Plan: digest, Peer: deviceFileTestPeer(t, n, alias), LocalDisplay: v1.SeedID("display", local), RemoteDisplay: v1.SeedID("display", remote), Send: allow, Receive: allow}}}
	}
	source := []pairNode{makeNode(hub, "upper", "hub", "b", plan), makeNode(hub, "lower", "hub", "c", plan)}
	targets := []pairNode{makeNode(b, "hub", "b", "hub", stage(b)), makeNode(c, "hub", "c", "hub", stage(c))}
	if extra {
		source = append(source, makeNode(hub, "side", "hub", "d", plan))
		targets = append(targets, makeNode(d, "hub", "d", "hub", stage(d)))
	}
	for i := range targets {
		targets[i].run.Operation = source[i].run.Operation
	}
	return source, targets
}
