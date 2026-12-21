package workspacev1

import "math"

// PairLayout stores geometry only. Order is by device ID, independent of
// which endpoint is local. Reverse travel uses the same ports and rearm.
type PairLayout struct {
	First, Second string
	Route         Route
}

type LayoutReview struct {
	UnavailableDevices  []string
	UnconfirmedDisplays []string
}

func (l PairLayout) Review(d Document) LayoutReview {
	var out LayoutReview
	for _, end := range []struct{ id, display string }{{l.First, l.Route.From.Display}, {l.Second, l.Route.To.Display}} {
		_, member := d.Spaces[d.Active].Members[end.id]
		if !member || !d.Live(end.id) {
			out.UnavailableDevices = append(out.UnavailableDevices, end.id)
		}
		screen := d.Displays[end.display]
		if !screen.Confirmed || screen.Device != end.id {
			out.UnconfirmedDisplays = append(out.UnconfirmedDisplays, end.display)
		}
	}
	return out
}

func (l PairLayout) validFor(d Document) bool {
	r := l.Review(d)
	return l.First < l.Second && len(r.UnavailableDevices) == 0 && len(r.UnconfirmedDisplays) == 0
}

func (d Document) PairLayout() (PairLayout, error) {
	if _, err := d.PairDigest(); err != nil {
		return PairLayout{}, err
	}
	first, last := d.Local, d.Local
	for id := range d.Devices {
		first = min(first, id)
		last = max(last, id)
	}
	routes := d.Spaces[d.Active].Routes
	r := routes[SeedID("route", d.Active+first)]
	l := PairLayout{first, last, r}
	if !l.validFor(d) || routes[SeedID("route", d.Active+last)] != (Route{From: r.To, To: r.From, Rearm: r.Rearm}) {
		return PairLayout{}, ErrDenied
	}
	return l, nil
}

// WithLayout never imports membership, device material, display confirmation
// or grants. Even undo is a fresh topology revision.
func (d Document) WithLayout(expected uint64, l PairLayout) (Document, error) {
	if expected != d.Revision || expected == math.MaxUint64 {
		return Document{}, ErrStale
	}
	old, err := d.PairLayout()
	if err != nil {
		return Document{}, err
	}
	if !l.validFor(d) || old == l {
		return Document{}, ErrDenied
	}
	next := d.Clone()
	next.Revision++
	routes := next.Spaces[next.Active].Routes
	routes[SeedID("route", d.Active+l.First)] = l.Route
	routes[SeedID("route", d.Active+l.Second)] = Route{From: l.Route.To, To: l.Route.From, Rearm: l.Route.Rearm}
	return next, next.Validate()
}
