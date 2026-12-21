//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/wininput"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestJointLayoutPreview(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	p := newPreviewPair(t, ctx)
	p.review(t, ctx, "activate")
	p.both(t, ctx, "activated")
	initial := pairState(t, p.nodes[0])
	overlap := control.EdgeOverlap{Local: control.EdgeSpan{Start: 10, End: 70}, Remote: control.EdgeSpan{Start: 25, End: 85}}
	review := func(expected, restore uint64, wrong bool) {
		t.Helper()
		for i, c := range p.clients {
			q := &p.requests[i]
			q.Intent, q.Approval, q.Revision = "layout", "", expected
			q.Layout = &localapi.LayoutDraft{ID: v1.SeedID("edit", string(rune('A'+expected))), Restore: restore}
			if restore == 0 {
				q.Layout.Edge, q.Layout.Overlap = "TOP", overlap
				if i == 1 {
					q.Layout.Edge, q.Layout.Overlap = "BOTTOM", overlap.Reversed()
					if wrong {
						q.Layout.Overlap.Local.End--
					}
				}
			}
			v, e := c.Cutover(ctx, *q)
			if e != nil || v.Code != "review" || restore == 0 && (v.Edge != string(q.Layout.Edge) || v.Overlap != q.Layout.Overlap) {
				t.Fatal(i, v.Code, v.Edge, e)
			}
			q.Approval = v.Approval
		}
	}
	review(1, 0, true)
	p.both(t, ctx, "peer_unconfirmed")
	for _, n := range p.nodes {
		if s := pairState(t, n); s.Pending != nil || s.Document.Revision != 1 {
			t.Fatal("mismatched edit persisted")
		}
	}
	review(1, 0, false)
	p.requests[0].Layout.Overlap.Local.End--
	if v, e := p.clients[0].Cutover(ctx, p.requests[0]); e != nil || v.Code != "blocked" {
		t.Fatal("changed approval", v.Code, e)
	}
	review(1, 0, false)
	p.both(t, ctx, "layout_committed")
	review(1, 0, false)
	p.both(t, ctx, "layout_committed")
	for i, c := range p.clients {
		q := p.requests[i]
		q.Layout = nil
		q.Intent = "input"
		q.Approval = ""
		q.Revision = 2
		v, e := c.Cutover(ctx, q)
		if e != nil || v.Code != "review" || v.Edge != string(p.requests[i].Layout.Edge) || v.Overlap != p.requests[i].Layout.Overlap {
			t.Fatal("input preview", v.Code, e)
		}
	}
	review(2, 1, false)
	p.both(t, ctx, "layout_committed")
	for i, n := range p.nodes {
		s := pairState(t, n)
		before, _ := initial.LayoutAt(1)
		after, e := s.LayoutAt(3)
		if e != nil || before != after || s.Document.Revision != 3 || len(s.History) != 2 || s.Floor != initial.Floor {
			t.Fatal("restore", e)
		}
		p.requests[i].Layout = nil
		p.requests[i].Revision = 3
	}
	p.review(t, ctx, "withdraw")
	p.both(t, ctx, "withdrawn")
}

func TestJointLayoutVerticalInput(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	p := newPreviewPair(t, ctx)
	p.review(t, ctx, "activate")
	p.both(t, ctx, "activated")
	devices := [2]*previewDesktop{newPreviewDesktop(), newPreviewDesktop()}
	for i, n := range p.nodes {
		n.operations.runner = devices[i].runner(n)
	}
	band := control.EdgeOverlap{Local: control.EdgeSpan{Start: 10, End: 70}, Remote: control.EdgeSpan{Start: 25, End: 85}}
	for _, intent := range []string{"layout", "input"} {
		for i, c := range p.clients {
			q := &p.requests[i]
			q.Intent, q.Approval = intent, ""
			edge := []control.ScreenEdge{"TOP", "BOTTOM"}[i]
			spans := band
			if i == 1 {
				spans = band.Reversed()
			}
			if intent == "layout" {
				q.Layout = &localapi.LayoutDraft{ID: v1.SeedID("edit", "vertical"), Edge: edge, Overlap: spans}
			} else {
				q.Layout = nil
				q.Revision = 2
			}
			r, e := c.Cutover(ctx, *q)
			if e != nil || r.Code != "review" || r.Edge != string(edge) || r.Overlap != spans {
				t.Fatal(i, intent, r.Code, e)
			}
			q.Approval = r.Approval
		}
		if intent == "layout" {
			p.both(t, ctx, "layout_committed")
		} else {
			p.both(t, ctx, "input_starting")
		}
	}
	hooks := [2]previewHook{previewRead(t, ctx, devices[0].hooks), previewRead(t, ctx, devices[1].hooks)}
	for i, h := range hooks {
		if !wininput.VerticalBoundary(h.boundary) {
			t.Fatal("legacy axis retained", i)
		}
		for _, pos := range []int32{500, []int32{0, 999}[i]} {
			if e := wininput.ObserveBoundaryHeight(h.boundary, control.InputAction{Kind: control.InputPointerMove, DeltaY: []int32{-1, 1}[i]}, pos, control.NormalizeEdgeHeight(500, 0, 1000)); e != nil {
				t.Fatal(e)
			}
		}
		h.wait(t, ctx, true)
		d := devices[1-i]
		intent := previewRead(t, ctx, d.armed)
		if !h.session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 3, DeltaY: -7}) || previewRead(t, ctx, d.events) != "move 3 -7" {
			t.Fatal("vertical input was not delivered", i)
		}
		intent.Height = control.NormalizeEdgeHeight(500, 0, 1000)
		d.returns <- intent
		h.wait(t, ctx, false)
	}
	for _, n := range p.nodes {
		if _, err := n.operations.Disconnect(ctx, localapi.OperationRequest{}); err != nil {
			t.Fatal(err)
		}
	}
}
