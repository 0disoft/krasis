package wininput

import v1 "github.com/0disoft/krasis/internal/workspacev1"

// Windows reports post-rotation physical rectangles. Compare their union
// with the virtual desktop used by the input adapter, without scaling twice.
func matchesDesktop(g DisplayGeometry, screens []v1.Screen) bool {
	if len(screens) == 0 || len(screens) > 16 || int(g.Count) != len(screens) {
		return false
	}
	a := screens[0].Rect
	left, top, right, bottom := a.Left, a.Top, a.Left, a.Top
	for _, s := range screens {
		if !s.Valid() {
			return false
		}
		r := s.Rect
		left = min(left, r.Left)
		top = min(top, r.Top)
		right = max(right, r.Left+r.Width)
		bottom = max(bottom, r.Top+r.Height)
	}
	return left == g.Left && top == g.Top && int64(right)-int64(left) == int64(g.Width) && int64(bottom)-int64(top) == int64(g.Height)
}
