package workspacev1

import "github.com/0disoft/krasis/internal/control"

// InputView gives each participant the same active routes, even when that
// participant was not a member of a previous space. The full selection
// digest is still required separately for every connection.
func (d Document) InputView(local string) (Document, error) {
	space := d.Spaces[d.Active]
	if _, ok := space.Members[local]; !ok || len(space.Members) != 3 || d.Validate() != nil {
		return Document{}, ErrDenied
	}
	d.Local = local
	d.Shortcuts = nil
	d.Spaces = map[string]Space{d.Active: space}
	if err := d.Validate(); err != nil {
		return Document{}, err
	}
	return d.Clone(), nil
}

// SelectedSplit derives both bands from the coordinator's committed routes.
// The physical snapshots are reviewed separately. Each real TLS link must
// still reproduce its segment's pair digest from the local pinned pair.
func (d Document) SelectedSplit(display string, edge control.ScreenEdge, screens map[string]Screen) (Split, error) {
	view, e := d.InputView(d.Local)
	if e != nil || view.Displays[display].Device != view.Local {
		return Split{}, ErrDenied
	}
	plan := Split{Revision: view.Revision - 1, Source: view.Local, Screen: screens[view.Local]}
	var segments []Segment
	for _, r := range view.Spaces[view.Active].Routes {
		if r.From.Display != display || r.From.Edge != edge {
			continue
		}
		target := view.Displays[r.To.Display].Device
		if target == view.Local || !view.Permissions(view.Local, target).Input {
			return Split{}, ErrDenied
		}
		pair := view
		pair.Devices = map[string]Device{view.Local: view.Devices[view.Local], target: view.Devices[target]}
		pair.Displays = map[string]Display{display: view.Displays[display], r.To.Display: view.Displays[r.To.Display]}
		projected, e := view.Project(pair)
		if e != nil {
			return Split{}, e
		}
		digest, e := projected.PairDigest()
		if e != nil {
			return Split{}, e
		}
		segments = append(segments, Segment{Target: target, Screen: screens[target], PairDigest: digest, Route: r})
	}
	if len(segments) != 2 {
		return Split{}, ErrDenied
	}
	return plan.Edit(plan.Revision, segments)
}
