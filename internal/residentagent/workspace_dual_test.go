//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agentlifecycle"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productidentity"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

func TestDualWorkspace(t *testing.T) {
	for _, mode := range []string{"disconnect", "corrupt", "stop", "suspend", "parallel"} {
		t.Run(mode, func(t *testing.T) { testDualWorkspace(t, mode) })
	}
}
func testDualWorkspace(t *testing.T, mode string) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	a, b, c, d := newFlowNode(t, ctx), newFlowNode(t, ctx), newFlowNode(t, ctx), newFlowNode(t, ctx)
	ports := newDeviceFilePorts()
	ports.link(t, a, b, "host", "target", ports.reserve(t).Addr().String())
	ports.link(t, c, d, "host", "target", ports.reserve(t).Addr().String())
	ports.link(t, a, d, "ledger-a", "ledger-d", ports.reserve(t).Addr().String())
	ports.link(t, c, b, "ledger-c", "ledger-b", ports.reserve(t).Addr().String())
	// Both diagonal channels must work with inbound control denied.
	for n, alias := range []string{"ledger-d", "ledger-c", "ledger-b", "ledger-a"} {
		if jointTest(mode) || mode == "partition" || mode == "exchange" || mode == "abort" || mode == "recover" {
			break
		}
		node := []flowNode{a, b, c, d}[n]
		if _, err := node.pairing.trust.SetInboundControl(deviceFileTestPeer(t, node, alias), false, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	x, y := stagePairNodes(t, ctx, a, b)
	u, v := stagePairNodes(t, ctx, c, d)
	pairs := []*previewPair{previewNodes(t, x, y), previewNodes(t, u, v)}
	var desktops [2][2]*previewDesktop
	plan := v2.Allocation{Port: workspaceTestPorts(t, 2)}
	for i, p := range pairs {
		p.review(t, ctx, "activate")
		p.both(t, ctx, "activated")
		s := pairState(t, p.nodes[0])
		for j, n := range p.nodes {
			desktops[i][j] = newPreviewDesktop()
			n.operations.runner = desktops[i][j].runner(n)
			p.requests[j].Group = &v2.Command{Group: s.GroupID(), Expected: s.Floor, Revision: s.Document.Revision, ID: v1.SeedID("op", "upgrade")}
		}
		p.review(t, ctx, "upgrade")
		p.both(t, ctx, "upgrade_done")
		plan.Groups = append(plan.Groups, v2.Group{ID: s.GroupID(), Source: s.Document.Local, Target: s.Document.Other(), Generation: s.Floor + 2, Revision: s.Document.Revision})
	}
	var hooks [2]previewHook
	var solo time.Duration
	measure := func(dual bool) time.Duration {
		if dual && mode == "parallel" {
			done := make(chan bool, 1)
			go func() {
				for range 1050 {
					if !hooks[1].session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaY: 1}) {
						done <- false
						return
					}
					select {
					case got := <-desktops[1][1].events:
						if got != "move 0 1" {
							done <- false
							return
						}
					case <-ctx.Done():
						return
					}

				}
				done <- true
			}()
			defer func() {
				if !previewRead(t, ctx, done) {
					t.Fatal("secondary input")
				}
			}()
			dual = false
		}
		times := make([]time.Duration, 0, 1000)
		for i := range 1050 {
			move := control.InputAction{Kind: control.InputPointerMove, DeltaX: int32(1 - i%2*2)}
			want := "move 1 0"
			if i%2 != 0 {
				want = "move -1 0"
			}
			start := time.Now()
			if !hooks[0].session.Offer(move) {
				t.Fatal("primary rejected")
			}
			if dual && !hooks[1].session.Offer(move) {
				t.Fatal("secondary rejected")
			}
			if got := previewRead(t, ctx, desktops[0][1].events); got != want {
				t.Fatal("primary", got)
			}
			if i >= 50 {
				times = append(times, time.Since(start))
			}
			if dual {
				if got := previewRead(t, ctx, desktops[1][1].events); got != want {
					t.Fatal("secondary", got)
				}
			}
		}
		slices.Sort(times)
		return times[949]
	}
	for i, p := range pairs {
		for j := range p.requests {
			q := &p.requests[j]
			q.Group.Expected++
			q.Group.ID = v1.SeedID("op", "shared")
			q.Allocation = &plan
		}
		p.review(t, ctx, "multi-group")
		p.both(t, ctx, "input_starting")
		// Re-submit both approvals while the first reservation is still live.
		p.both(t, ctx, "blocked")
		hooks[i] = previewRead(t, ctx, desktops[i][0].hooks)
		previewRead(t, ctx, desktops[i][1].hooks)
		hooks[i].cross(t, ctx, 0)
		previewRead(t, ctx, desktops[i][1].armed)
		if !hooks[i].session.Offer(control.InputAction{Kind: control.InputKeyDown, Code: uint32(30 + i)}) || previewRead(t, ctx, desktops[i][1].events) != []string{"+30", "+31"}[i] {
			t.Fatal("crossed input")
		}
		if mode == "disconnect" || mode == "parallel" {
			if i == 0 {
				solo = measure(false)
			} else {
				dual := measure(true)
				t.Logf("primary p95 solo=%s dual=%s change=%.1f%%", solo, dual, 100*float64(dual-solo)/float64(solo))
			}
		}
	}
	for _, p := range pairs {
		for _, n := range p.nodes {
			s, e := appsettings.ReadPairState(n.operations.localAppData)
			if e != nil {
				t.Fatal(e)
			}
			if !s.Outstanding || s.Transition.AllocationDigest != plan.Digest() {
				t.Fatal("inconsistent reservations")
			}
		}
	}
	if jointTest(mode) || mode == "partition" || mode == "exchange" || mode == "deny" || mode == "abort" || mode == "recover" {
		testExchange(t, ctx, pairs, desktops, hooks, plan, mode)
		return
	}
	stop := func(i int) {
		done := make(chan struct{}, 2)
		for _, n := range pairs[i].nodes {
			go func() { n.operations.Disconnect(ctx, localapi.OperationRequest{}); done <- struct{}{} }()
		}
		for range 2 {
			previewRead(t, ctx, done)
		}
		for _, n := range pairs[i].nodes {
			n.operations.mu.Lock()
			ended := n.operations.sessionDone
			n.operations.mu.Unlock()
			if ended != nil {
				previewRead(t, ctx, ended)
			}
			s := pairState(t, n)
			if s.Outstanding || !s.Transition.Ledger.Groups[i].Released || s.Transition.Ledger.Groups[1-i].Released {
				t.Fatal("unverified or foreign release", s.Transition)
			}
		}
	}
	if mode != "disconnect" && mode != "parallel" {
		var ends [4]<-chan struct{}
		for i, p := range pairs {
			for j, n := range p.nodes {
				n.operations.mu.Lock()
				ends[2*i+j] = n.operations.sessionDone
				n.operations.mu.Unlock()
			}
		}
		if mode == "corrupt" {
			base := pairs[1].nodes[1].operations.localAppData
			paths, err := productidentity.ResolveWindowsPaths(base)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(paths.Root, "launch", "workspace-v1-pair.json")
			if err = os.WriteFile(path, []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			for _, ch := range ends {
				previewRead(t, ctx, ch)
			}
			if _, err = appsettings.ReadPairState(base); err == nil {
				t.Fatal("corruption overwritten")
			}
			return
		}
		if mode == "suspend" {
			o := pairs[1].nodes[1].operations
			o.mu.Lock()
			o.sessionStop(&agentlifecycle.TransitionError{Event: agentlifecycle.EventSuspend})
			o.mu.Unlock()
		} else {
			pairs[1].nodes[0].operations.Disconnect(ctx, localapi.OperationRequest{})
		}
		for _, ch := range ends[2:] {
			previewRead(t, ctx, ch)
		}
	} else {
		stop(1)
	}
	if hooks[1].session.Offer(control.InputAction{Kind: control.InputKeyDown, Code: 32}) {
		t.Fatal("retired input accepted")
	}
	if previewRead(t, ctx, desktops[1][1].events) != "-31" {
		t.Fatal("held key")
	}
	if !hooks[0].session.Active() || !hooks[0].session.Offer(control.InputAction{Kind: control.InputKeyUp, Code: 30}) || previewRead(t, ctx, desktops[0][1].events) != "-30" {
		t.Fatal("other group interrupted")
	}
	if mode == "suspend" {
		p := pairs[1]
		p.both(t, ctx, "blocked")
		for j, n := range p.nodes {
			state := pairState(t, n)
			if state.Outstanding {
				t.Fatal("uncertain release")
			}
			q := &p.requests[j]
			q.Allocation = nil
			q.Group.Expected = state.Floor
			q.Group.ID = v1.SeedID("op", "resume")
		}
		p.review(t, ctx, "session")
		p.both(t, ctx, "input_starting")
		fresh := previewRead(t, ctx, desktops[1][0].hooks)
		previewRead(t, ctx, desktops[1][1].hooks)
		fresh.cross(t, ctx, 0)
		previewRead(t, ctx, desktops[1][1].armed)
		if !fresh.session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 5}) || previewRead(t, ctx, desktops[1][1].events) != "move 5 0" {
			t.Fatal("fresh pair")
		}
		if !hooks[0].session.Active() {
			t.Fatal("resume changed primary")
		}
		for _, n := range p.nodes {
			n.operations.Disconnect(ctx, localapi.OperationRequest{})
		}
	}
	stop(0)
}

// The coordination and exchange routes bind consecutive ports. An ephemeral
// first port alone says nothing about its neighbours.
func workspaceTestPorts(t *testing.T, count int) uint16 {
	t.Helper()
	for range 32 {
		first, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		base := first.Addr().(*net.TCPAddr).Port
		listeners := []net.Listener{first}
		for i := 1; i < count && base+i <= 65535; i++ {
			l, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(base+i)))
			if err != nil {
				break
			}
			listeners = append(listeners, l)
		}
		for _, l := range listeners {
			l.Close()
		}
		if len(listeners) == count {
			return uint16(base)
		}
	}
	t.Fatal("no contiguous workspace ports")
	return 0
}
