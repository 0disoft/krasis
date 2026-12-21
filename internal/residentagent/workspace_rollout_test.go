//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestWorkspaceRolloutCeiling(t *testing.T) {
	for i, a := range []string{"TEST", "OPT_IN", "VERIFIED"} {
		for j, b := range []string{"TEST", "OPT_IN", "VERIFIED"} {
			want := a
			if i > j {
				want = "OFF"
			}
			if admittedRing(a, b) != want {
				t.Fatal(a, b)
			}
		}
		if admittedRing(a, "PAUSED") != "OFF" || admittedRing("unknown", a) != "OFF" {
			t.Fatal(a)
		}
	}
}

func TestWorkspaceRolloutMixed(t *testing.T) {
	for _, first := range []int{0, 1} {
		t.Run([]string{"listener-first", "connector-first"}[first], func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			a, b, p, ports := desktopRolloutPair(t, ctx)
			nodes := []flowNode{a, b}
			var both atomic.Bool
			for i, n := range nodes {
				n.operations.updates.WorkspaceRuntime = func() peerupdate.WorkspaceRuntime {
					if i != first && !both.Load() {
						return peerupdate.WorkspaceRuntime{Mode: "IDLE", Ring: "OFF"}
					}
					return n.operations.workspaceRuntime()
				}
			}
			ports.start(t, ctx)
			p.review(t, ctx, "activate")
			inspect := func() peerupdate.WorkspaceRuntime {
				r, e := p.clients[first].Update(ctx, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "INSPECT_PROGRESS", Peer: p.requests[first].Review.Peer})
				if e != nil || r.Code != "peer_status" || r.LocalWorkspace.Ring != "TEST" {
					t.Fatal(r.Code, e, r.LocalWorkspace)
				}
				return r.PeerWorkspace
			}
			if r := inspect(); r.Ring != "OFF" || r.Mode != "IDLE" {
				t.Fatal(r)
			}
			if r, e := p.clients[first].Cutover(ctx, p.requests[first]); e != nil || r.Code != "blocked" {
				t.Fatal(r.Code, e)
			}
			for _, n := range nodes {
				if !appsettings.LegacyInputAllowed(n.operations.localAppData) {
					t.Fatal("one-sided activation")
				}
			}
			both.Store(true)
			waitDeviceFile(t, ctx, "runtime negotiation", func() bool { return inspect().Ring == "TEST" })
			p.both(t, ctx, "activated")
			for _, n := range nodes {
				if appsettings.LegacyInputAllowed(n.operations.localAppData) {
					t.Fatal("legacy overlap")
				}
			}
			both.Store(false)
			waitDeviceFile(t, ctx, "suspended rollout", func() bool { return inspect().Ring == "OFF" })
			p.review(t, ctx, "withdraw")
			p.both(t, ctx, "withdrawn")
			for i, n := range nodes {
				if !appsettings.LegacyInputAllowed(n.operations.localAppData) || deviceFileTestPeer(t, n, []string{"b", "a"}[i]) != p.requests[i].Review.Peer {
					t.Fatal("lost original pairing")
				}
			}
		})
	}
}
