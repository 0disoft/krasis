package workspacev1

import (
	"slices"

	"github.com/0disoft/krasis/internal/control"
)

// ExteriorScreen resolves one edge without assuming enumeration order.
// Reject a duplicate identity only on the display that would own the edge.
func ExteriorScreen(current []Screen, edge control.ScreenEdge) (Screen, error) {
	if len(current) == 0 || len(current) > 16 {
		return Screen{}, ErrDenied
	}
	var rects [16]control.MonitorRect
	for i, s := range current {
		rects[i] = s.Rect
	}
	idx, ok := control.ExteriorMonitor(rects[:len(current)], edge)
	if !ok || !current[idx].Valid() {
		return Screen{}, ErrDenied
	}
	for i, s := range current {
		if i != idx && s.Physical == current[idx].Physical {
			return Screen{}, ErrDenied
		}
	}
	return current[idx], nil
}

// ReconfirmTarget drafts exactly one refreshed destination after hotplug.
// A new digest must be approved before this revision can be used.
func (s Split) ReconfirmTarget(expected uint64, target string, current []Screen) (Split, error) {
	if err := s.Validate(); err != nil {
		return Split{}, err
	}
	if expected != s.Revision {
		return Split{}, ErrStale
	}
	parts := slices.Clone(s.Segments)
	for i, part := range parts {
		if part.Target != target {
			continue
		}
		now, err := ExteriorScreen(current, part.Route.To.Edge)
		if err != nil || now.Physical != part.Screen.Physical || now == part.Screen {
			return Split{}, ErrDenied
		}
		parts[i].Screen = now
		return s.Edit(expected, parts)
	}
	return Split{}, ErrDenied
}
