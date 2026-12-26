//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

func jointTest(mode string) bool { return strings.HasPrefix(mode, "joint") }
func TestWorkspaceExchange(t *testing.T) {
	for _, mode := range []string{"joint", "joint-resume", "joint-tail", "joint-partition", "joint-missing", "joint-abort", "joint-mixed", "exchange", "deny", "abort", "recover", "partition"} {
		t.Run(mode, func(t *testing.T) { testDualWorkspace(t, mode) })
	}
}
func testExchange(t *testing.T, ctx context.Context, pairs []*previewPair, ds [2][2]*previewDesktop, hooks [2]previewHook, plan v2.Allocation, mode string) {
	joint := jointTest(mode)
	if joint {
		for i, h := range hooks {
			if !h.session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 7}) || previewRead(t, ctx, ds[i][1].events) != "move 7 0" {
				t.Fatal("old motion")
			}
		}
	}
	port := workspaceTestPorts(t, 4)
	var req [4]localapi.CutoverRequest
	for i, p := range pairs {
		for j, n := range p.nodes {
			k := 2*i + j
			q := p.requests[j]
			c := *q.Group
			c.ID = v1.SeedID("exchange", "first")
			c.Expected++
			q.Group = &c
			q.Intent = "swap"
			q.JointMotion = joint && !(mode == "joint-mixed" && k == 3)
			if mode == "joint-abort" {
				q.Intent = "rollback"
			}
			q.Approval = ""
			q.Port = port
			q.Review.Peer = deviceFileTestPeer(t, n.flowNode, []string{"ledger-d", "ledger-c", "ledger-b", "ledger-a"}[k])
			q.Review.Send = v1.Permissions{Input: true}
			q.Review.Receive = q.Review.Send
			req[k] = q
		}
	}
	review := func() {
		for k, q := range req {
			q.Approval = ""
			r, e := pairs[k/2].clients[k%2].Cutover(ctx, q)
			if mode == "deny" {
				if r.Code != "blocked" || e != nil {
					t.Fatal(r, e)
				}
				continue
			}
			if r.Code != "review" || e != nil {
				t.Fatal("review", k, r.Code, e)
			}
			req[k].Approval = r.Approval
		}
	}
	all := func(want string) {
		done := make(chan string, 4)
		for k, q := range req {
			go func() {
				r, e := pairs[k/2].clients[k%2].Cutover(ctx, q)
				if e != nil || r.Code != want {
					done <- fmt.Sprint(k, " ", r.Code, " ", e, " ", r.Unconfirmed)
				} else {
					done <- ""
				}
			}()
		}
		for range 4 {
			if msg := previewRead(t, ctx, done); msg != "" {
				t.Error(want, msg)
			}
		}
		if t.Failed() {
			t.FailNow()
		}
	}
	review()
	if mode == "deny" {
		for _, h := range hooks {
			if !h.session.Active() {
				t.Fatal("preflight stopped input")
			}
		}
		return
	}
	if mode == "joint-mixed" {
		all("peer_unconfirmed")
		for _, h := range hooks {
			if !h.session.Active() {
				t.Fatal("stopped on unsupported exchange")
			}
		}
		return
	}
	if mode == "joint-resume" {
		// A partition after preparation leaves the same four local releases.
		for k, q := range req {
			o := pairs[k/2].nodes[k%2].operations
			o.Disconnect(ctx, localapi.OperationRequest{})
			j, e := appsettings.OpenPairJournal(o.localAppData)
			if e != nil {
				t.Fatal(e)
			}
			m := o.motionRelease.Load()
			if m == nil {
				t.Fatal("missing local release")
			}
			if e = j.PrepareJoint(*q.Group, plan, false, m.proof(q.Group.ID)); e != nil {
				t.Fatal(e)
			}
			if e = j.Close(); e != nil {
				t.Fatal(e)
			}
		}
		review()
	}
	if mode == "joint-tail" {
		// Keep real release evidence but model three admitted movements per
		// source lost in transit after the last observed placement.
		for _, p := range pairs {
			for _, n := range p.nodes {
				n.operations.Disconnect(ctx, localapi.OperationRequest{})
			}
			src := p.nodes[0].operations
			saved := *src.motionRelease.Load()
			saved.end.Sent += 3
			src.motionRelease.Store(&saved)
		}
		review()
	}
	if mode == "joint-missing" {
		for _, p := range pairs {
			for _, n := range p.nodes {
				n.operations.Disconnect(ctx, localapi.OperationRequest{})
			}
		}
		saved := pairs[0].nodes[0].operations.motionRelease.Swap(nil)
		review()
		all("peer_unconfirmed")
		for i := range 2 {
			o := pairs[0].nodes[i].operations
			if i == 0 {
				o.motionRelease.Store(saved)
			} else {
				altered := *o.motionRelease.Load()
				altered.end.Sent++
				o.motionRelease.Store(&altered)
			}
			retry := req[i]
			retry.Approval = ""
			if got := o.Cutover(ctx, retry); got.Code != "motion_sealed" {
				t.Fatal("unverified retry", got)
			}
		}
		for _, p := range pairs {
			for _, n := range p.nodes {
				state := pairState(t, n)
				if state.Outstanding || state.Transition.Phase != "prepared" || state.Transition.AllocationDigest != "pending" {
					t.Fatal("not sealed", state.Transition)
				}
			}
		}
		return
	}
	if mode == "joint-abort" {
		all("rollback_done")
		for _, p := range pairs {
			for _, n := range p.nodes {
				state := pairState(t, n)
				if state.Outstanding || state.Transition.Phase != "aborted" || !state.Transition.MotionConfirmed() || !state.OriginalPairAssigned() {
					t.Fatal("abort", state.Transition)
				}
			}
		}
		return
	}
	if mode == "joint-partition" || mode == "partition" {
		split, stop := context.WithTimeout(ctx, 800*time.Millisecond)
		defer stop()
		done := make(chan localapi.CutoverResult, 3)
		for i := range 3 {
			go func() { done <- pairs[i/2].nodes[i%2].operations.Cutover(split, req[i]) }()
		}
		for range 3 {
			result := previewRead(t, ctx, done)
			if result.Code != "peer_unconfirmed" || result.Unconfirmed == "" {
				t.Fatal("unrecognized missing device", result)
			}
		}
		for k := range req {
			n := pairs[k/2].nodes[k%2]
			state, e := appsettings.ReadPairState(n.operations.localAppData)
			if e != nil || state.Transition.Ledger.Swap != nil || !state.Outstanding {
				t.Fatal("partial approval changed a reservation", e)
			}
		}
		return
	}
	if mode == "abort" || mode == "recover" {
		for _, p := range pairs {
			for _, n := range p.nodes {
				n.operations.Disconnect(ctx, localapi.OperationRequest{})
			}
		}
		for k, q := range req {
			j, err := appsettings.OpenPairJournal(pairs[k/2].nodes[k%2].operations.localAppData)
			if err != nil {
				t.Fatal(err)
			}
			if k < 3 {
				if err = j.PrepareExchange(*q.Group, plan, false); err != nil {
					t.Fatal(err)
				}
				if k < 2 {
					x := j.State().Transition.Ledger.Swap
					for _, phase := range []string{"released", "committed"} {
						if phase == "committed" && (mode == "abort" || k == 1) {
							break
						}
						votes := map[string]v2.Vote{}
						for _, g := range x.Before {
							for _, id := range []string{g.Source, g.Target} {
								votes[id] = v2.Vote{Digest: x.Digest(), Phase: phase, Released: true}
							}
						}
						if err = j.RecoverExchange(*q.Group, phase, votes); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			j.Close()
		}
		// The review made before disconnect cannot authorize a different
		// session lifetime, even with the same saved plan and command.
		if r, err := pairs[1].clients[1].Cutover(ctx, req[3]); err != nil || r.Code != "blocked" {
			t.Fatal("stale session approval", r.Code, err)
		}
		if mode == "abort" {
			for i := range req {
				req[i].Intent = "rollback"
			}
			review()
			all("rollback_done")
			for _, p := range pairs {
				for _, n := range p.nodes {
					if s := pairState(t, n); s.Outstanding || s.Transition.Phase != "aborted" {
						t.Fatal("abort", s.Transition)
					} else {
						if !n.operations.groupStatus(s).MultipleGroups {
							t.Fatal("original assignment unavailable after abort")
						}
						next := s.Transition.Command
						next.Expected = s.Floor
						next.ID = v1.SeedID("swap", "fresh")
						if s.CheckExchange(next, plan, false) == nil {
							t.Fatal("aborted generation reused")
						}
						fresh := v2.Allocation{Port: plan.Port, Groups: append([]v2.Group(nil), plan.Groups...)}
						for i := range fresh.Groups {
							fresh.Groups[i].Generation = s.Floor
						}
						if s.CheckExchange(next, fresh, false) != nil {
							t.Fatal("cannot recover after abort")
						}
					}
				}
			}
			return
		}
		review()
	}
	all("input_starting")
	for i := range pairs {
		if got := previewRead(t, ctx, ds[i][1].events); got != fmt.Sprintf("-%d", 30+i) {
			t.Fatal("old key", got)
		}
		if hooks[i].session.Active() {
			t.Fatal("old source")
		}
		hooks[i] = previewRead(t, ctx, ds[i][0].hooks)
		previewRead(t, ctx, ds[i][1].hooks)
	}
	all("blocked")
	if joint {
		var digest string
		for _, p := range pairs {
			for _, n := range p.nodes {
				state, err := appsettings.ReadPairState(n.operations.localAppData)
				if err != nil {
					t.Fatal(err)
				}
				end := n.operations.motionRelease.Load()
				wantSent := uint64(1)
				if mode == "joint-tail" {
					wantSent = 4
				}
				if end == nil || state.Document.Local != end.end.Device {
					t.Fatal("missing release")
				}
				if end.end.Device == plan.Groups[0].Source || end.end.Device == plan.Groups[1].Source {
					if end.end.Sent != wantSent || len(end.end.Received) != 0 {
						t.Fatal("wrong admitted range", end)
					}
				} else if end.end.Sent != 0 || len(end.end.Received) != 1 || !end.end.Received[0].Applied || end.end.Received[0].End != 1 {
					t.Fatal("missing motion", end)
				}
				if !state.Transition.MotionConfirmed() || digest != "" && digest != state.Transition.AllocationDigest {
					t.Fatal("joint proof", state.Transition)
				}
				digest = state.Transition.AllocationDigest
			}
		}
	}
	for k, q := range req {
		client := pairs[k/2].clients[k%2]
		actual, err := client.Readiness(ctx, q.Review.Peer)
		assigned := plan.Groups[k/2].ID
		if k%2 == 1 {
			assigned = plan.Groups[1-k/2].ID
		}
		if err != nil || actual.Group == nil || actual.Group.ID != assigned || actual.Group.Phase != "swap_committed" {
			t.Fatal("missing current assignment", k, actual.Group, err)
		}
		old, err := client.Readiness(ctx, pairs[k/2].requests[k%2].Review.Peer)
		if err != nil || old.Group != nil {
			t.Fatal("previous peer shown as current", k, old.Group, err)
		}
		q.JointMotion = false
		q.Intent = "group-status"
		q.Approval = ""
		q.Group = nil
		q.Allocation = nil
		status, err := client.Cutover(ctx, q)
		if err != nil || status.Group == nil || status.Group.AssignedID != assigned || status.Group.ID != plan.Groups[k/2].ID {
			t.Fatal("CLI assignment", status, err)
		}
	}
	for i, h := range hooks {
		h.cross(t, ctx, 0)
		target := ds[1-i][1]
		previewRead(t, ctx, target.armed)
		if !h.session.Offer(control.InputAction{Kind: control.InputKeyDown, Code: uint32(40 + i)}) || previewRead(t, ctx, target.events) != fmt.Sprintf("+%d", 40+i) {
			t.Fatal("wrong target")
		}
	}
	if mode == "exchange" || mode == "joint" {
		x, e := plan.ExchangeFor(*req[0].Group)
		if e != nil {
			t.Fatal(e)
		}
		plan.Groups = x.After
		for k := range req {
			q := &req[k]
			q.Allocation = &plan
			q.Group.Expected++
			q.Group.ID = v1.SeedID("exchange", "reverse")
			q.Review.Peer = pairs[k/2].requests[k%2].Review.Peer
		}
		review()
		all("input_starting")
		for i := range pairs {
			if got := previewRead(t, ctx, ds[i][1].events); got != fmt.Sprintf("-%d", 41-i) {
				t.Fatal("reverse release", got)
			}
			hooks[i] = previewRead(t, ctx, ds[i][0].hooks)
			previewRead(t, ctx, ds[i][1].hooks)
		}
		for i, h := range hooks {
			h.cross(t, ctx, 0)
			previewRead(t, ctx, ds[i][1].armed)
			if !h.session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 7}) || previewRead(t, ctx, ds[i][1].events) != "move 7 0" {
				t.Fatal("wrong reverse target")
			}
		}
	}
	for _, p := range pairs {
		for _, n := range p.nodes {
			n.operations.Disconnect(ctx, localapi.OperationRequest{})
		}
	}
	all("blocked")
}
