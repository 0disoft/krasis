package workspacev1

import (
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func splitFixture(edge control.ScreenEdge) Split {
	screen := func(label string, w, h int32, scale uint32, rotation uint16) Screen {
		return Screen{Physical: SeedID("monitor", label), Stamp: 3, Rect: control.MonitorRect{Left: -920, Top: -700, Width: w, Height: h}, ScaleMilli: scale, Rotation: rotation}
	}
	plan := Split{Revision: 1, Source: a, Screen: screen("hub", 1920, 1080, 1250, 0)}
	for i, id := range []string{b, c} {
		to := screen("b", 1280, 720, 1500, 0)
		if i == 1 {
			to = screen("c", 1080, 1920, 1000, 90)
		}
		plan.Segments = append(plan.Segments, Segment{Target: id, PairDigest: id + id, Screen: to, Route: Route{
			From: Port{Display: ab, Edge: edge, Span: []control.EdgeSpan{{Start: 2, End: 49}, {Start: 50, End: 98}}[i]},
			To:   Port{Display: []string{ac, bc}[i], Edge: edge.Opposite(), Span: control.EdgeSpan{Start: 10, End: 85}}, Rearm: 64}})
	}
	return plan
}

func TestSplitEveryPixel(t *testing.T) {
	for _, edge := range []control.ScreenEdge{control.ScreenEdgeTop, control.ScreenEdgeBottom, control.ScreenEdgeLeft, control.ScreenEdgeRight} {
		plan := splitFixture(edge)
		r := plan.Screen.Rect
		extent := plan.Screen.extent(edge)
		for i := int32(-1); i <= extent; i++ {
			x, y := r.Left, r.Top
			if edge.Vertical() {
				x += i
				if !edge.Low() {
					y += r.Height - 1
				}
			} else {
				y += i
				if !edge.Low() {
					x += r.Width - 1
				}
			}
			crossing, err := plan.Resolve(x, y)
			matched := false
			for _, part := range plan.Segments {
				lo, hi, _ := part.Route.From.Span.PixelBounds(extent)
				if i < lo || i > hi {
					continue
				}
				matched = true
				if err != nil || crossing.Target != part.Target || crossing.Edge != edge.Opposite() || crossing.Display != part.Route.To.Display {
					t.Fatal(edge, i, err, crossing)
				}
				dst := part.Screen.Rect
				if !dst.Contains(crossing.X, crossing.Y) {
					t.Fatal("off display", crossing)
				}
				pos := crossing.Y - dst.Top
				if edge.Vertical() {
					pos = crossing.X - dst.Left
				}
				start, end, _ := part.Route.To.Span.PixelBounds(part.Screen.extent(edge))
				if pos < start || pos > end || i == lo && pos != start || i == hi && pos != end {
					t.Fatal("entry", edge, i, pos, start, end)
				}
				if pixel, e := crossing.Height.Coordinate(0, part.Screen.extent(edge)); e != nil || pixel != pos {
					t.Fatal("wire coordinate", pixel, pos)
				}
			}
			if !matched && err == nil {
				t.Fatal("gap or outside", edge, i)
			}
		}
		if _, err := plan.Resolve(r.Left+10, r.Top+10); err == nil {
			t.Fatal("interior")
		}
	}
}
func TestSplitConflictsAndHotplug(t *testing.T) {
	plan := splitFixture(control.ScreenEdgeRight)
	draft := plan.Segments
	draft[1].Route.From.Span.Start = 49
	if plan.Validate() == nil {
		t.Fatal("inclusive overlap")
	}
	draft[1].Route.From.Span.Start = 50
	plan.Screen.Rect.Height = 49
	_, end, _ := draft[0].Route.From.Span.PixelBounds(49)
	start, _, _ := draft[1].Route.From.Span.PixelBounds(49)
	if end != start {
		t.Fatal("fixture must share one physical pixel", end, start)
	}
	if plan.Validate() == nil {
		t.Fatal("pixel overlap")
	}
	plan = splitFixture(control.ScreenEdgeRight)
	if _, err := plan.Edit(0, plan.Segments); err == nil {
		t.Fatal("stale edit")
	}
	edited, err := plan.Edit(1, []Segment{plan.Segments[1], plan.Segments[0]})
	if err != nil || edited.Revision != 2 || edited.Segments[0].Target != b {
		t.Fatal("sort", err)
	}
	edited.Segments[0].Route.From.Span.End = 40
	if plan.Segments[0].Route.From.Span.End != 49 {
		t.Fatal("mutated original")
	}
	original := plan.Screen
	right := original
	right.Physical = SeedID("monitor", "extra")
	right.Rect.Left += original.Rect.Width
	if ConfirmScreen(original, []Screen{right, original}, control.ScreenEdgeRight) == nil {
		t.Fatal("local seam")
	}
	if ConfirmScreen(right, []Screen{right, original}, control.ScreenEdgeRight) != nil {
		t.Fatal("reordered")
	}
	right.Physical = original.Physical
	if ConfirmScreen(original, []Screen{original, right}, control.ScreenEdgeLeft) == nil {
		t.Fatal("ambiguous hardware")
	}
	for _, change := range []func(*Screen){func(s *Screen) { s.Stamp++ }, func(s *Screen) { s.Rotation = 90 }, func(s *Screen) { s.ScaleMilli++ }, func(s *Screen) { s.Physical = b }} {
		now := original
		change(&now)
		if ConfirmScreen(original, []Screen{now}, control.ScreenEdgeLeft) == nil {
			t.Fatal("stale confirmation")
		}
	}
}
