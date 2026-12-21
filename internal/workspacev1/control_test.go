package workspacev1

import (
	"github.com/0disoft/krasis/internal/control"
	"strings"
	"testing"
	"time"
)

var a, b, c = SeedID("device", "a"), SeedID("device", "b"), SeedID("device", "c")
var ab, ac, bc = SeedID("route", "ab"), SeedID("route", "ac"), SeedID("route", "bc")

func fixture() Document {
	d := Document{Schema: Schema, Revision: 1, Local: a, Active: a, Devices: map[string]Device{}, Displays: map[string]Display{}, Spaces: map[string]Space{}}
	for id, k := range map[string]string{a: "a", b: "b", c: "c"} {
		d.Devices[id] = Device{Key: strings.Repeat(k, 64), Generation: 1}
		d.Displays[id] = Display{id, true}
	}
	route := func(x, y string, s control.EdgeSpan) Route {
		return Route{Port{x, control.ScreenEdgeRight, s}, Port{y, control.ScreenEdgeLeft, control.EdgeSpan{Start: 2, End: 98}}, 64}
	}
	d.Spaces[a] = Space{Members: map[string]string{a: "", b: "", c: ""}, Routes: map[string]Route{ab: route(a, b, control.EdgeSpan{Start: 2, End: 49}), ac: route(a, c, control.EdgeSpan{Start: 50, End: 98}), bc: route(b, c, control.EdgeSpan{Start: 2, End: 98})}, Grants: []Grant{{Source: a, Target: b, Revision: 1, Input: true, Files: true}, {Source: a, Target: c, Revision: 1, Input: true}}}
	return d
}
func TestWorkspaceV1Handoff(t *testing.T) {
	d := fixture()
	now := time.Now()
	for h, want := range map[int32]string{25: ab, 75: ac} {
		if id, _, ok := d.Resolve(a, control.ScreenEdgeRight, control.NormalizeEdgeHeight(h, 0, 101)); !ok || id != want {
			t.Fatal(h, id)
		}
	}
	x, err := NewCoordinator(d, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10000; i++ {
		p, _ := x.Prepare(ab, now)
		q, _ := x.Prepare(ac, now)
		if x.Accept(p, 1, now) == nil || x.Commit(p, now, true, true) != nil || x.Commit(q, now, true, true) == nil || x.Accept(p, 1, now) != nil {
			t.Fatal(i)
		}
		r, _ := x.Prepare(bc, now)
		if r.Source != a || x.Commit(r, now, true, true) != nil || x.Accept(p, 2, now) == nil || x.Accept(r, 1, now) != nil {
			t.Fatal(i)
		}
		x.Release(true)
	}
	s := d.Spaces[a]
	s.Grants[1].Source = b
	x, _ = NewCoordinator(d, 1)
	p, _ := x.Prepare(ab, now)
	if x.Commit(p, now, true, true) != nil {
		t.Fatal()
	}
	if _, err := x.Prepare(bc, now); err == nil {
		t.Fatal("transitive grant")
	}
	x.LoseLeader()
	if x.RecoverLeader(4, b, map[string]uint64{a: 4, b: 4}) == nil || x.RecoverLeader(4, b, map[string]uint64{a: 4, b: 4, c: 4}) != nil || x.Accept(p, 1, now) == nil {
		t.Fatal("partition")
	}
	r := s.Routes[ac]
	r.From.Span.Start = 49
	s.Routes[ac] = r
	if d.Validate() == nil {
		t.Fatal("inclusive overlap")
	}
}
func TestWorkspaceV1Fences(t *testing.T) {
	d := fixture()
	x, _ := NewCoordinator(d, 1)
	now := time.Now()
	for i := 0; i < 4; i++ {
		p, _ := x.Prepare(ab, now)
		if i == 0 {
			if x.Commit(p, now.Add(time.Second), true, true) == nil {
				t.Fatal()
			}
			continue
		}
		if x.Commit(p, now, true, true) != nil || x.Renew(p, now) != nil {
			t.Fatal()
		}
		switch i {
		case 1:
			if x.Accept(p, 2, now) == nil {
				t.Fatal()
			}
		case 2:
			if x.Renew(p, now.Add(LeaseTTL)) == nil {
				t.Fatal()
			}
		case 3:
			next, _ := d.Rotate(1, b, d.Devices[b].Key, strings.Repeat("d", 64), true)
			if x.Apply(next, false) == nil {
				t.Fatal()
			}
		}
		if x.Accept(p, 1, now) == nil {
			t.Fatal("retired")
		}
		if _, err := x.Prepare(ab, now); err == nil {
			t.Fatal("release required")
		}
		x.Release(true)
	}
	if _, err := x.Prepare(ab, now); err == nil {
		t.Fatal("revoked")
	}
}
func TestWorkspaceV1Rotation(t *testing.T) {
	d := fixture()
	now := time.Now()
	old := d.Devices[b].Key
	cp := Checkpoint{Source: a, SourceKey: d.Devices[a].Key, Target: b, Key: old, Workspace: a, Grant: 1, Generation: 1, ContentHash: old, Size: 100, Offset: 50, Until: now.Add(time.Minute)}
	if _, err := d.Resume(cp, now, old, false); err != nil {
		t.Fatal(err)
	}
	n, err := d.Rotate(1, b, old, strings.Repeat("d", 64), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = n.Resume(cp, now, old, true); err == nil {
		t.Fatal()
	}
	s := n.Spaces[a]
	s.Grants = append(s.Grants, Grant{Source: a, Target: b, Revision: 2, Files: true})
	n.Spaces[a] = s
	if _, err = n.Resume(cp, now, old, false); err == nil {
		t.Fatal()
	}
	if updated, err := n.Resume(cp, now, old, true); err != nil || updated.Generation != 2 {
		t.Fatal(err)
	}
	n.Spaces[b] = Space{Members: map[string]string{a: ""}}
	if _, err = n.Select(2, b, map[string]uint64{a: 3}); err == nil {
		t.Fatal()
	}
	if next, err := n.Select(2, b, map[string]uint64{a: 3, b: 3, c: 3}); err != nil || next.Active != b || n.Active != a {
		t.Fatal(err)
	}
}

func TestHandoffReleasedDisplay(t *testing.T) {
	d := fixture()
	x, err := NewCoordinator(d, 1)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	first, err := x.Prepare(ab, now)
	if err != nil || x.Commit(first, now, true, true) != nil {
		t.Fatal(err)
	}
	wrong := first
	wrong.Term++
	if x.AdvanceFloor(40) == nil || x.ConfirmHandoff(wrong) == nil || x.Accept(first, 1, now) != nil {
		t.Fatal("stale confirmation")
	}
	if x.ConfirmHandoff(first) != nil || x.Accept(first, 2, now) == nil || x.ConfirmHandoff(first) == nil {
		t.Fatal("release did not retire binding")
	}
	if x.AdvanceFloor(40) != nil || x.AdvanceFloor(39) == nil {
		t.Fatal("floor regression")
	}
	if _, err = x.Prepare(ac, now); err == nil {
		t.Fatal("jumped from wrong screen")
	}
	next, err := x.Prepare(bc, now)
	if err != nil || next.Term != 41 || next.Source != a || next.Target != c || x.Commit(next, now, true, true) != nil {
		t.Fatal(next, err)
	}
	x.Release(true)
	if _, err = x.Prepare(bc, now); err == nil {
		t.Fatal("return retained foreign display")
	}
}

func TestCandidateSelection(t *testing.T) {
	for _, mode := range []string{"chosen", "expired", "cancel", "higher-floor", "revision"} {
		t.Run(mode, func(t *testing.T) {
			d := fixture()
			s := d.Spaces[d.Active]
			first := s.Routes[bc]
			first.From.Span.End = 49
			second := first
			second.From.Span = control.EdgeSpan{Start: 50, End: 98}
			s.Routes[bc], s.Routes[ac] = first, second
			x, err := NewCoordinator(d, 1)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			old, e := x.Prepare(ab, now)
			if e != nil || x.Commit(old, now, true, true) != nil {
				t.Fatal(e)
			}
			p, e := x.Prepare(bc, now)
			q, f := x.Prepare(ac, now)
			if e != nil || f != nil || x.Accept(p, 1, now) == nil || x.Accept(q, 1, now) == nil || x.Accept(old, 1, now) != nil {
				t.Fatal("authority before selection")
			}
			floor := old.Term
			switch mode {
			case "expired":
				now = now.Add(CandidateTTL)
			case "cancel":
				x.DiscardCandidates()
			case "higher-floor":
				floor += 5
			case "revision":
				d.Revision++
				if x.Apply(d, true) != nil || x.SelectHandoff(old, p, now) == nil || x.Commit(q, now, true, true) == nil {
					t.Fatal("accepted stale revision")
				}
				return
			}
			if x.SelectHandoff(old, p, now) != nil || x.Commit(q, now, true, true) == nil || x.Accept(old, 2, now) == nil || x.AdvanceFloor(floor) != nil {
				t.Fatal("selection fence")
			}
			next, e := x.Prepare(bc, now)
			if e != nil || (next == p) != (mode == "chosen") || next.Term != floor+1 || x.Commit(next, now, true, true) != nil || x.Accept(next, 1, now) != nil {
				t.Fatal("wrong reservation", e)
			}
		})
	}
}
