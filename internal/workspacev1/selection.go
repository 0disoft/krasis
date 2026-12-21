package workspacev1

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"slices"
)

// Selection uses a shared view rooted at the same coordinator in both
// rosters. An observer need not be a member of every space.
type Selection struct {
	Before  Document
	Target  string
	Attempt uint64
}

func (s Selection) Members() []string {
	ids := map[string]bool{}
	for _, key := range []string{s.Before.Active, s.Target} {
		for id := range s.Before.Spaces[key].Members {
			ids[id] = true
		}
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func (s Selection) Digest() (string, error) {
	d := s.Before
	if s.Attempt == 0 || d.Revision >= math.MaxUint64-2 || d.Validate() != nil || d.Active == s.Target {
		return "", ErrInvalid
	}
	if _, ok := d.Spaces[s.Target]; !ok {
		return "", ErrInvalid
	}
	raw, e := json.Marshal(s)
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}

// Project restricts the selected space to a directly paired link. Never
// carry a grant, route or object checkpoint over from the previous space.
func (d Document) Project(pair Document) (Document, error) {
	a, b := pair.Local, pair.Other()
	if a != d.Local && b != d.Local {
		return Document{}, ErrDenied
	}
	space := d.Spaces[d.Active]
	for _, id := range []string{a, b} {
		if _, ok := space.Members[id]; !ok || !d.Live(id) || d.Devices[id].Key != pair.Devices[id].Key || d.Role(id) != pair.Role(id) {
			return Document{}, ErrDenied
		}
	}
	out := pair.Clone()
	out.Active, out.Revision = d.Active, d.Revision
	part := Space{Members: map[string]string{a: "", b: ""}, Routes: map[string]Route{}}
	for _, g := range space.Grants {
		if !(g.Source == a && g.Target == b || g.Source == b && g.Target == a) {
			continue
		}
		p := pair.Permissions(g.Source, g.Target)
		if g.Input && !p.Input || g.Files && !p.Files || g.Text && !p.Text || g.Images && !p.Images {
			return Document{}, ErrDenied
		}
		part.Grants = append(part.Grants, g)
	}
	for _, r := range space.Routes {
		from, to := d.Displays[r.From.Display], d.Displays[r.To.Display]
		if !(from.Device == a && to.Device == b || from.Device == b && to.Device == a) {
			continue
		}
		key := SeedID("route", d.Active+from.Device)
		if _, ok := part.Routes[key]; ok || !from.Confirmed || !to.Confirmed || pair.Displays[r.From.Display] != from || pair.Displays[r.To.Display] != to {
			return Document{}, ErrDenied
		}
		part.Routes[key] = r
	}
	out.Spaces = map[string]Space{d.Active: part}
	_, err := out.PairDigest()
	return out, err
}
