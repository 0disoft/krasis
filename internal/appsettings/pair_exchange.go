package appsettings

import (
	"slices"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

func consumed(id string) string { return v1.SeedID("swap-input", id) }

// CheckExchange accepts a reviewed current allocation or the exact unfinished
// decision. A committed input run is single-use even after a clean release.
func (s PairState) CheckExchange(c v2.Command, a v2.Allocation, abort bool) error {
	x, e := a.ExchangeFor(c)
	t := s.Transition
	if e != nil || s.InputV4() || !s.Modern() || t == nil || c.Group != s.GroupID() || c.Revision != s.Document.Revision || c.ID == s.Operation {
		return v1.ErrDenied
	}
	g, _, ok := x.Member(s.Document.Local, false)
	if !ok {
		return v1.ErrDenied
	}
	if prev := t.Ledger.Swap; prev != nil {
		if prev.ID == x.ID {
			if t.Command != c || prev.Digest() != x.Digest() || s.Outstanding || slices.Contains(t.Used, consumed(c.ID)) || abort && prev.Phase == "committed" || !abort && prev.Phase == "aborted" {
				return v1.ErrStale
			}
			return nil
		}
		// A cancelled reverse swap leaves the switched pairs in place.
		// Keep the advanced floor even though the targets did not change.
		current := prev.After
		switch prev.Phase {
		case "aborted":
			current = slices.Clone(prev.Before)
			for i := range current {
				current[i].Generation = s.Floor
			}
		case "committed":
		// The decision is binding even if a participant crashed before
		// consuming its one-shot input reservation.
		default:
			return v1.ErrStale
		}
		if c.Expected != s.Floor || !slices.Equal(current, x.Before) {
			return v1.ErrStale
		}
	} else if t.Intent != "multi-group" || s.Floor != g.Generation || a.Digest() != t.AllocationDigest {
		return v1.ErrStale
	}
	if slices.Contains(t.Used, c.ID) || slices.Contains(t.Used, consumed(c.ID)) {
		return v1.ErrStale
	}
	return nil
}

func (j *PairJournal) PrepareExchange(c v2.Command, a v2.Allocation, abort bool) error {
	return j.prepareExchange(c, a, abort, "", "")
}

func (j *PairJournal) PrepareJoint(c v2.Command, a v2.Allocation, abort bool, proof string) error {
	if proof != "" && !v1.ValidHex(proof, 32) {
		return v1.ErrInvalid
	}
	return j.prepareExchange(c, a, abort, "pending", proof)
}

func (j *PairJournal) prepareExchange(c v2.Command, a v2.Allocation, abort bool, motion, proof string) error {
	s := j.State()
	if e := s.CheckExchange(c, a, abort); e != nil {
		return e
	}
	if s.Outstanding {
		return v1.ErrDenied
	}
	if s.Transition.Command == c {
		if s.Transition.AllocationDigest != motion {
			return v1.ErrStale
		}
		return nil
	}
	x, e := a.ExchangeFor(c)
	if e != nil {
		return e
	}
	s.Floor = c.Expected + 1
	s.Transition = &Transition{AllocationDigest: motion, Command: c, Intent: "swap", Phase: x.Phase, Used: append(s.Transition.Used, c.ID), Ledger: v2.Ledger{Groups: slices.Clone(x.Before), Swap: &x}}
	if proof != "" {
		s.Transition.Used = append(s.Transition.Used, proof)
	}
	return j.persist(s)
}

// Only the live four-party barrier may consume the committed decision.
func (j *PairJournal) ReserveExchange(c v2.Command, a v2.Allocation) error {
	s := j.State()
	if s.CheckExchange(c, a, false) != nil || s.Transition.Command != c || s.Transition.Phase != "committed" {
		return v1.ErrStale
	}
	g, _, ok := s.Transition.Ledger.Swap.Member(s.Document.Local, true)
	if !ok {
		return v1.ErrDenied
	}
	s.Outstanding = true
	s.Sending = g.Source == s.Document.Local
	s.Transition.Used = append(s.Transition.Used, consumed(c.ID))
	return j.persist(s)
}

// The swap already contains both allocations. Its otherwise unused
// AllocationDigest binds the reviewed motion result to the swap ID.
func (t *Transition) MotionConfirmed() bool {
	return t.Intent == "swap" && v1.ValidHex(t.AllocationDigest, 64) && slices.Contains(t.Used, v1.SeedID("joint-motion", t.Command.ID+t.AllocationDigest))
}

func (j *PairJournal) ConfirmJoint(c v2.Command, digest string) error {
	s := j.State()
	t := s.Transition
	if t == nil || t.Command != c || t.Intent != "swap" || t.Phase != "prepared" || t.AllocationDigest != "pending" || s.Outstanding || !v1.ValidHex(digest, 64) {
		return v1.ErrStale
	}
	t.AllocationDigest = digest
	t.Used = append(t.Used, v1.SeedID("joint-motion", c.ID+digest))
	return j.persist(s)
}
