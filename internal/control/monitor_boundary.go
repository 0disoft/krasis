package control

import (
	"math"
	"math/bits"
)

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
	return ExteriorMonitor(monitors[:], edge)
}

// ExteriorMonitor chooses a unique extreme on a connected desktop. Work in
// backend units, rejecting overlaps, disconnected islands and point contacts.
func ExteriorMonitor(monitors []MonitorRect, edge ScreenEdge) (int, bool) {
	if len(monitors) == 0 || len(monitors) > 16 || !edge.Valid() {
		return 0, false
	}
	var joins [16]uint16
	best, tied := 0, false
	coordinate := func(r MonitorRect) int32 {
		switch edge {
		case ScreenEdgeRight:
			return r.Left + r.Width
		case ScreenEdgeBottom:
			return r.Top + r.Height
		case ScreenEdgeTop:
			return r.Top
		}
		return r.Left
	}
	for i, r := range monitors {
		if !r.Valid() {
			return 0, false
		}
		for j, q := range monitors[:i] {
			x := int64(min(r.Left+r.Width, q.Left+q.Width)) - int64(max(r.Left, q.Left))
			y := int64(min(r.Top+r.Height, q.Top+q.Height)) - int64(max(r.Top, q.Top))
			if x > 0 && y > 0 {
				return 0, false
			}
			if x == 0 && y > 0 || y == 0 && x > 0 {
				joins[i] |= 1 << j
				joins[j] |= 1 << i
			}
		}
		if i == 0 {
			continue
		}
		a, b := coordinate(r), coordinate(monitors[best])
		if a == b {
			tied = true
		} else if (a < b) == edge.Low() {
			best, tied = i, false
		}
	}
	seen := uint16(1)
	for todo := seen; todo != 0; {
		i := bits.TrailingZeros16(todo)
		todo &^= 1 << i
		todo |= joins[i] &^ seen
		seen |= joins[i]
	}
	if tied || bits.OnesCount16(seen) != len(monitors) {
		return 0, false
	}
	return best, true
}
