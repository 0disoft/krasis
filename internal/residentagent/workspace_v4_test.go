//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

func TestInputV4Cutover(t *testing.T) {
	for _, base := range []string{"pair", "group"} {
		t.Run(base, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			p := newPreviewPair(t, ctx)
			p.review(t, ctx, "activate")
			p.both(t, ctx, "activated")
			set := func(intent string) {
				s := pairState(t, p.nodes[0])
				for i := range p.requests {
					p.requests[i].Group = &v2.Command{Group: s.GroupID(), Expected: s.Floor, Revision: s.Document.Revision, ID: v1.SeedID("test", intent)}
				}
			}
			if base == "group" {
				set("upgrade")
				p.review(t, ctx, "upgrade")
				p.both(t, ctx, "upgrade_done")
			}
			prior := pairState(t, p.nodes[0])
			for _, n := range p.nodes {
				policy := n.operations.positionPolicy(prior.GroupID(), prior.Document.Revision, control.MonitorRect{Width: 100, Height: 100}, true)
				policy.Replaced()
				for range 100 {
					policy.ObserveWait(time.Millisecond)
				}
			}
			set("upgrade-v4")
			p.review(t, ctx, "upgrade-v4")
			// A different ALPN must fail before either side prepares a record.
			if base == "pair" {
				old := p.requests[1]
				p.requests[1].Intent = "upgrade"
				p.requests[1].Approval = ""
				r, e := p.clients[1].Cutover(ctx, p.requests[1])
				if e != nil || r.Code != "review" {
					t.Fatal(e, r)
				}
				p.requests[1].Approval = r.Approval
				p.both(t, ctx, "peer_unconfirmed")
				p.requests[1] = old
				for _, n := range p.nodes {
					if pairState(t, n).InputV4() {
						t.Fatal("mixed peers committed")
					}
				}
			}
			j, e := appsettings.OpenPairJournal(p.nodes[0].operations.localAppData)
			if e != nil {
				t.Fatal(e)
			}
			if e = j.PrepareChange("upgrade-v4", *p.requests[0].Group); e != nil {
				t.Fatal(e)
			}
			if e = j.Close(); e != nil {
				t.Fatal(e)
			}
			p.both(t, ctx, "upgrade-v4_done")
			p.both(t, ctx, "upgrade-v4_done")
			for i, n := range p.nodes {
				s := pairState(t, n)
				if !s.InputV4() || s.Floor != prior.Floor+1 || s.Outstanding || appsettings.LegacyInputAllowed(n.operations.localAppData) {
					t.Fatal("unsafe transition")
				}
				if n.operations.pauseEligible(s.GroupID(), s.Document.Revision) {
					t.Fatal("pre-upgrade sample qualified v4 pause")
				}
				policy := n.operations.positionPolicy(s.GroupID(), s.Document.Revision, control.MonitorRect{Width: 100, Height: 100}, true)
				policy.Replaced()
				for range 100 {
					policy.ObserveWait(time.Millisecond)
				}
				if g := n.operations.groupStatus(s); g.Replaced != 1 || g.PositionP99Micros != 1000 || g.SkipPositions {
					t.Fatal("v4 statistics", g)
				}
				q := p.requests[i]
				q.Intent = "session"
				q.Approval = ""
				r, e := p.clients[i].Cutover(ctx, q)
				if e != nil || r.Code != "input_v4_required" {
					t.Fatal("legacy write", e, r)
				}
			}
			// A crashed supervisor cannot mint a second lease or downgrade.
			set("session-v4")
			for i, n := range p.nodes {
				cmd := *p.requests[i].Group
				j, e := appsettings.OpenPairJournal(n.operations.localAppData)
				if e != nil {
					t.Fatal(e)
				}
				if e = j.ReserveInputV4(cmd, i == 0); e != nil {
					t.Fatal(e)
				}
				if e = j.Close(); e != nil {
					t.Fatal(e)
				}
				j, e = appsettings.OpenPairJournal(n.operations.localAppData)
				if e != nil {
					t.Fatal(e)
				}
				next := cmd
				next.Expected++
				next.ID = v1.SeedID("test", "next")
				if j.ReserveInputV4(next, i == 0) == nil || j.PrepareChange("rollback-v4", next) == nil || j.ReleaseGroup(next) == nil {
					t.Fatal("unverified release")
				}
				if e = j.ReleaseGroup(cmd); e != nil {
					t.Fatal(e)
				}
				if j.ReserveInputV4(cmd, i == 0) == nil || j.ReserveGroup(next, i == 0) == nil {
					t.Fatal("replay or downgrade")
				}
				if e = j.Close(); e != nil {
					t.Fatal(e)
				}
			}
			set("rollback-v4")
			p.review(t, ctx, "rollback-v4")
			p.both(t, ctx, "rollback-v4_done")
			p.both(t, ctx, "rollback-v4_done")
			for _, n := range p.nodes {
				s := pairState(t, n)
				if s.Schema != prior.Schema || s.Floor != prior.Floor+3 || s.Outstanding || s.Digest != prior.Digest {
					t.Fatal("rollback")
				}
			}
		})
	}
}
