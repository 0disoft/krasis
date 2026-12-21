package workspacev1

import (
	"math"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestReconfirmTargetOnly(t *testing.T) {
	s := splitFixture("RIGHT")
	old := s.Segments[0]
	now := old.Screen
	now.Stamp++
	now.ScaleMilli = 1250
	other := now
	other.Physical = SeedID("screen", "replacement")
	for _, bad := range [][]Screen{nil, {old.Screen}, {now, now}, {other}} {
		if _, err := s.ReconfirmTarget(1, old.Target, bad); err == nil {
			t.Fatal("invalid replacement", bad)
		}
	}
	if _, err := s.ReconfirmTarget(2, old.Target, []Screen{now}); err == nil {
		t.Fatal("stale revision")
	}
	n, e := s.ReconfirmTarget(1, old.Target, []Screen{now})
	if e != nil || n.Revision != 2 || n.Segments[0].Screen != now || n.Segments[1] != s.Segments[1] || s.Segments[0] != old {
		t.Fatal(n, e)
	}
	a, _ := s.Digest()
	b, _ := n.Digest()
	if a == b {
		t.Fatal("old approval reused")
	}
}

func TestMixedScaleEntryAccuracy(t *testing.T) {
	for _, edge := range []control.ScreenEdge{"LEFT", "RIGHT", "TOP", "BOTTOM"} {
		for _, scale := range []uint32{1000, 1250, 1500} {
			for _, rotation := range []uint16{0, 90, 180, 270} {
				s := splitFixture(edge)
				p := &s.Segments[0]
				dst := &p.Screen
				dst.ScaleMilli = scale
				dst.Rotation = rotation
				dst.Rect.Width = 1920000 / int32(scale)
				dst.Rect.Height = 1080000 / int32(scale)
				if rotation%180 != 0 {
					dst.Rect.Width, dst.Rect.Height = dst.Rect.Height, dst.Rect.Width
				}
				lo, hi, _ := p.Route.From.Span.PixelBounds(s.Screen.extent(edge))
				r := s.Screen.Rect
				for i := lo; i <= hi; i++ {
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
					c, err := s.Resolve(x, y)
					if err != nil || c.Target != p.Target {
						t.Fatal(edge, scale, rotation, i, err)
					}
					pos := c.Y - dst.Rect.Top
					if edge.Vertical() {
						pos = c.X - dst.Rect.Left
					}
					ideal := (.10 + .75*float64(i-lo)/float64(hi-lo)) * float64(dst.extent(edge)-1)
					wire, e := c.Height.Coordinate(0, dst.extent(edge))
					if e != nil || wire != pos || math.Abs(float64(pos)-ideal) > 1 {
						t.Fatal(edge, scale, rotation, i, pos, ideal, wire)
					}
				}
			}
		}
	}
}
