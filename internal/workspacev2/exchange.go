package workspacev2

import (
	"slices"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// ExchangeFor binds a swap to the last allocation, including both generations.
// The new generation must be strictly newer than either old reservation.
func (a Allocation) ExchangeFor(c Command) (Exchange, error) {
	if !c.Valid() || len(a.Groups) != 2 || c.Expected != max(a.Groups[0].Generation, a.Groups[1].Generation) || a.Port < 1024 || a.Port == 65535 {
		return Exchange{}, v1.ErrDenied
	}
	x := Exchange{ID: c.ID, Phase: "prepared", Before: slices.Clone(a.Groups), After: slices.Clone(a.Groups)}
	for i := range x.After {
		x.After[i].Generation = c.Expected + 1
		x.After[i].Target = x.Before[1-i].Target
	}
	if !(Ledger{Groups: x.Before, Swap: &x}).Valid(c.Expected+1, c.Revision) {
		return Exchange{}, v1.ErrDenied
	}
	return x, nil
}
func (x Exchange) Member(local string, after bool) (Group, int, bool) {
	groups := x.Before
	if after {
		groups = x.After
	}
	for i, g := range groups {
		if g.Source == local || g.Target == local {
			return g, i, true
		}
	}
	return Group{}, 0, false
}
