package control

import "math"

// MonitorRect uses the local backend's desktop units. Right and bottom are
// exclusive. Only normalized EdgeHeight values leave the local session.
type MonitorRect struct {
	Left, Top, Width, Height int32
}

func (r MonitorRect) Valid() bool {
	return r.Width >= 3 && r.Height >= 3 &&
		int64(r.Left)+int64(r.Width) <= math.MaxInt32 &&
		int64(r.Top)+int64(r.Height) <= math.MaxInt32
}

func (r MonitorRect) Contains(x, y int32) bool {
	return r.Valid() && x >= r.Left && x < r.Left+r.Width && y >= r.Top && y < r.Top+r.Height
}

// DualMonitorEdge accepts two touching, non-overlapping rectangles and one
// unambiguous exterior edge. Ties need an explicit monitor selector and are
// excluded from this preview.
func DualMonitorEdge(monitors [2]MonitorRect, edge ScreenEdge) (int, bool) {
	return SelectMonitorEdge(monitors, edge, "")
}

// SelectMonitorEdge resolves a physical position independently of enumeration
// order. An explicit selection may use a recessed exterior, never a local seam.
func SelectMonitorEdge(monitors [2]MonitorRect, edge, slot ScreenEdge) (int, bool) {
	a, b := monitors[0], monitors[1]
	if !edge.Valid() || !a.Valid() || !b.Valid() {
		return 0, false
	}
	ar, ab := a.Left+a.Width, a.Top+a.Height
	br, bb := b.Left+b.Width, b.Top+b.Height
	horizontalJoin := (ar == b.Left || br == a.Left) && max(a.Top, b.Top) < min(ab, bb)
	verticalJoin := (ab == b.Top || bb == a.Top) && max(a.Left, b.Left) < min(ar, br)
	if !horizontalJoin && !verticalJoin {
		return 0, false
	}
	if slot != "" {
		if !slot.Valid() || slot.Vertical() != verticalJoin {
			return 0, false
		}
		first := a.Left < b.Left
		if verticalJoin {
			first = a.Top < b.Top
		}
		// On the join axis, only the outside monitor can own this edge.
		if edge.Vertical() == verticalJoin && edge != slot {
			return 0, false
		}
		if first == slot.Low() {
			return 0, true
		}
		return 1, true
	}
	an, bn := a.Left, b.Left
	switch edge {
	case ScreenEdgeRight:
		an, bn = ar, br
	case ScreenEdgeTop:
		an, bn = a.Top, b.Top
	case ScreenEdgeBottom:
		an, bn = ab, bb
	}
	if an == bn {
		return 0, false
	}
	if (an < bn) == edge.Low() {
		return 0, true
	}
	return 1, true
}
