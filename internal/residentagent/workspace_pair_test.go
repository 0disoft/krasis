//go:build linux || windows

package residentagent

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

type pairPort struct{ down, up chan uint32 }

func (p *pairPort) Press(_ context.Context, k control.PressedToken) error {
	p.down <- k.Code
	return nil
}
func (p *pairPort) Release(_ context.Context, k control.PressedToken) error {
	p.up <- k.Code
	return nil
}
func (p *pairPort) Move(context.Context, int32, int32) error  { return nil }
func (p *pairPort) Wheel(context.Context, int32, int32) error { return nil }

type pairNode struct {
	flowNode
	run PairRun
}

func pairNodes(t *testing.T, ctx context.Context) (pairNode, pairNode) {
	a, b := newFlowNode(t, ctx), newFlowNode(t, ctx)
	ports := newDeviceFilePorts()
	ports.link(t, a, b, "host", "target", ports.reserve(t).Addr().String())
	return stagePairNodes(t, ctx, a, b)
}
func stagePairNodes(t *testing.T, ctx context.Context, a, b flowNode) (pairNode, pairNode) {
	stage := func(n flowNode, local, remote, alias string) pairNode {
		o := n.operations
		o.localAppData = t.TempDir()
		p := o.Migration(ctx, v1.Request{Action: "check"})
		if p.Code != "checked" {
			t.Fatal(p)
		}
		s := o.Migration(ctx, v1.Request{Action: "stage", Operation: v1.SeedID("stage", local), Plan: p.Plan})
		if !s.Staged {
			t.Fatal(s)
		}
		allow := v1.Permissions{Input: true, Text: true, Images: true, Files: true}
		return pairNode{n, PairRun{Operation: v1.SeedID("op", "first"), Stage: s.Revision, Review: v1.PairReview{Plan: p.Plan, Peer: deviceFileTestPeer(t, n, alias), LocalDisplay: v1.SeedID("display", local), RemoteDisplay: v1.SeedID("display", remote), Send: allow, Receive: allow}}}
	}
	return stage(a, "a", "b", "target"), stage(b, "b", "a", "host")
}
func pairState(t *testing.T, n pairNode) appsettings.PairState {
	j, err := appsettings.OpenPairJournal(n.operations.localAppData)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	return j.State()
}
func runPair(t *testing.T, ctx context.Context, a, b pairNode, mode string) {
	t.Helper()
	left, right := net.Pipe()
	actions := make(chan control.InputAction, 1)
	actions <- control.InputAction{Kind: control.InputKeyDown, Code: 30}
	port := &pairPort{make(chan uint32, 2), make(chan uint32, 2)}
	a.run.Sending = true
	a.run.Actions = actions
	b.run.Port = port
	sender, receiver := make(chan error, 1), make(chan error, 1)
	go func() { sender <- a.operations.RunWorkspacePair(ctx, left, a.run) }()
	go func() { receiver <- b.operations.RunWorkspacePair(ctx, right, b.run) }()
	if mode == "reject" {
		se, re := <-sender, <-receiver
		if se == nil || re == nil || len(port.down) != 0 || ctx.Err() != nil {
			t.Fatal("expected rejection", se, re)
		}
		return
	}
	select {
	case code := <-port.down:
		if code != 30 {
			t.Fatal(code)
		}
	case err := <-sender:
		t.Fatal("send", err, <-receiver)
	case err := <-receiver:
		t.Fatal("receive", err, <-sender)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if res, _ := b.operations.Connect(ctx, localapi.OperationRequest{PeerAlias: "host"}); res.Code == "connect_started" {
		t.Fatal("legacy admission")
	}
	switch mode {
	case "drop":
		left.Close()
	case "revoke":
		if _, err := b.pairing.trust.SetInboundControl(b.run.Review.Peer, false, time.Now()); err != nil {
			t.Fatal(err)
		}
		actions <- control.InputAction{Kind: control.InputKeyDown, Code: 31}
	default:
		close(actions)
	}
	se, re := <-sender, <-receiver
	if mode == "clean" && (se != nil || re != nil) {
		t.Fatal(se, re)
	}
	if mode != "clean" && (se == nil || re == nil) {
		t.Fatal("uncertain release", se, re)
	}
	if mode == "revoke" && !errors.Is(re, v1.ErrDenied) {
		t.Fatal(re)
	}
	if len(port.down) != 0 || len(port.up) != 1 || <-port.up != 30 {
		t.Fatal("unreleased or extra key")
	}
}
func TestPairCutover(t *testing.T) {
	for _, mode := range []string{"clean", "mismatch", "stale", "stop", "drop", "revoke"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			a, b := pairNodes(t, ctx)
			switch mode {
			case "mismatch":
				b.run.Review.Send.Files = false
				runPair(t, ctx, a, b, "reject")
				if !appsettings.LegacyInputAllowed(a.operations.localAppData) || !appsettings.LegacyInputAllowed(b.operations.localAppData) {
					t.Fatal("mismatched grants committed")
				}
			case "stale":
				if _, err := appsettings.SetDeviceGroup(a.operations.localAppData, a.run.Review.Peer, "Work"); err != nil {
					t.Fatal(err)
				}
				runPair(t, ctx, a, b, "reject")
			case "stop":
				if err := appsettings.SaveResume(a.operations.localAppData, appsettings.Resume{ManualStop: true}); err != nil {
					t.Fatal(err)
				}
				runPair(t, ctx, a, b, "reject")
			case "clean":
				runPair(t, ctx, a, b, mode)
				runPair(t, ctx, b, a, mode)
				client := deviceFileTestClient(t, a.flowNode)
				status, err := client.Migration(ctx, v1.Request{Action: "pair-status"})
				if err != nil || status.Code != "pair_committed" || status.Plan != "" || status.Operation != "" {
					t.Fatal(status, err)
				}
				rollback := a.operations.Migration(ctx, v1.Request{Action: "rollback", Expected: a.run.Stage, Operation: v1.SeedID("op", "undo")})
				if rollback.Code == "rolled_back" {
					t.Fatal("staging rollback removed active proposal")
				}
				x, y := pairState(t, a), pairState(t, b)
				if x.Digest != y.Digest || x.Document.Local == y.Document.Local || !x.Committed || !y.Committed || x.Outstanding || y.Outstanding || x.Floor != 3 || y.Floor != 3 {
					t.Fatal("decision or term mismatch")
				}
				for _, n := range []pairNode{a, b} {
					res, _ := n.operations.Connect(ctx, localapi.OperationRequest{PeerAlias: "old"})
					if res.Code != "workspace_active" {
						t.Fatal("legacy contract admitted", res.Code)
					}
				}
				if _, err := appsettings.SetDeviceGroup(a.operations.localAppData, a.run.Review.Peer, "Changed"); err != nil {
					t.Fatal(err)
				}
				runPair(t, ctx, a, b, "reject")
				a.run.Withdraw = true
				b.run.Withdraw = true
				left, right := net.Pipe()
				done := make(chan error, 1)
				go func() { done <- a.operations.RunWorkspacePair(ctx, left, a.run) }()
				if err := b.operations.RunWorkspacePair(ctx, right, b.run); err != nil {
					t.Fatal(err)
				}
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				if !appsettings.LegacyInputAllowed(a.operations.localAppData) || !appsettings.LegacyInputAllowed(b.operations.localAppData) {
					t.Fatal("legacy fence remains")
				}
				a.run.Withdraw = false
				b.run.Withdraw = false
				runPair(t, ctx, a, b, "reject")
				if deviceFileTestPeer(t, a.flowNode, "target") != a.run.Review.Peer {
					t.Fatal("changed pairing")
				}
			default:
				runPair(t, ctx, a, b, mode)
				if !pairState(t, a).Outstanding || pairState(t, b).Outstanding {
					t.Fatal("lost release receipt")
				}
				if mode == "drop" {
					runPair(t, ctx, a, b, "clean")
					if x := pairState(t, a); x.Outstanding || x.Floor != 3 {
						t.Fatal("missing recovery barrier")
					}
					return
				}
				runPair(t, ctx, a, b, "reject")
			}
		})
	}
}
