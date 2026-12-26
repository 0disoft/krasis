package appsettings

import (
	"slices"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

type Transition struct {
	PreviousSchema   string `json:",omitempty"`
	AllocationPort   uint16 `json:",omitempty"`
	AllocationDigest string `json:",omitempty"`
	Command          v2.Command
	Intent, Phase    string
	Used             []string
	Ledger           v2.Ledger
}

func (s PairState) Modern() bool    { return s.Schema == v2.Schema || s.InputV4() }
func (s PairState) GroupID() string { return v1.SeedID("group", s.Document.Active+s.Operation) }
func (s PairState) validTransition() bool {
	t := s.Transition
	if !s.Modern() {
		return s.Schema == "krasis.pair-state/v1" && t == nil
	}
	if t == nil || !s.Committed || s.Retired || s.Selection != nil || s.Leader != nil || s.Pending != nil || s.Split.Digest != "" || s.ReviewedPlan != "" {
		return false
	}
	c := t.Command
	if !c.Valid() || c.Group != s.GroupID() || c.Revision != s.Document.Revision || c.Expected+1 != s.Floor || !slices.Contains(t.Used, c.ID) {
		return false
	}
	if !s.InputV4() && t.PreviousSchema != "" {
		return false
	}
	if s.InputV4() {
		if t.PreviousSchema != "krasis.pair-state/v1" && t.PreviousSchema != v2.Schema {
			return false
		}
		switch t.Intent {
		case "upgrade-v4", "rollback-v4":
			return !s.Outstanding && (t.Phase == "prepared" || t.Intent == "upgrade-v4" && t.Phase == "done") && t.AllocationPort == 0 && t.AllocationDigest == "" && t.Ledger.Swap == nil && len(t.Ledger.Groups) == 0
		case "session-v4":
			if t.Ledger.Swap != nil {
				return false
			}
		default:
			return false
		}
	}
	if t.Intent == "multi-group" {
		if t.Phase != "done" || t.Ledger.Swap != nil || len(t.Ledger.Groups) != 2 {
			return false
		}
		a := v2.Allocation{Groups: slices.Clone(t.Ledger.Groups), Port: t.AllocationPort}
		for i, g := range a.Groups {
			if g.ID != c.Group {
				continue
			}
			if g.Released == s.Outstanding || s.Outstanding && s.Sending != (g.Source == s.Document.Local) || !s.Document.Live(g.Source) || !s.Document.Live(g.Target) || !s.Document.Permissions(g.Source, g.Target).Input {
				return false
			}
			a.Groups[i].Released = false
		}
		return a.Valid(c) && a.Digest() == t.AllocationDigest
	}
	if t.AllocationDigest != "" {
		pending := t.AllocationDigest == "pending" && t.Phase == "prepared"
		if t.Ledger.Swap == nil || !pending && !t.MotionConfirmed() {
			return false
		}
	}
	if t.AllocationPort != 0 || !t.Ledger.Valid(s.Floor, c.Revision) {
		return false
	}
	if x := t.Ledger.Swap; x != nil {
		if t.Intent != "swap" || x.ID != c.ID || t.Phase != x.Phase || !s.Outstanding && s.Sending {
			return false
		}
		if s.Outstanding && (x.Phase != "committed" || !slices.Contains(t.Used, consumed(c.ID))) {
			return false
		}
		for _, groups := range [][]v2.Group{x.Before, x.After} {
			for _, g := range groups {
				if g.ID == c.Group && s.Document.Live(g.Source) && s.Document.Live(g.Target) && s.Document.Permissions(g.Source, g.Target).Input {
					return !s.Outstanding || s.Sending == (s.Document.Local == g.Source)
				}
			}
		}
		return false
	}
	if t.Phase == "prepared" {
		return !s.Outstanding && len(t.Ledger.Groups) == 0 && (t.Intent == "upgrade" || t.Intent == "rollback")
	}
	if t.Phase != "done" {
		return false
	}
	if t.Intent == "upgrade" {
		return !s.Outstanding && len(t.Ledger.Groups) == 0
	}
	if (t.Intent != "session" && !(s.InputV4() && t.Intent == "session-v4")) || len(t.Ledger.Groups) != 1 {
		return false
	}
	g := t.Ledger.Groups[0]
	return g.ID == c.Group && g.Generation == s.Floor && g.Released != s.Outstanding && s.Document.Live(g.Source) && s.Document.Live(g.Target) && s.Document.Permissions(g.Source, g.Target).Input && (!s.Outstanding || s.Sending == (g.Source == s.Document.Local))
}

// OriginalPairAssigned checks the recorded assignment only. Actual admission
// still requires release, fresh generation, live grants and bilateral review.
func (s PairState) OriginalPairAssigned() bool {
	t := s.Transition
	if t == nil || t.Ledger.Swap == nil {
		return true
	}
	x := t.Ledger.Swap
	committed := x.Phase == "committed" && slices.Contains(t.Used, consumed(x.ID))
	if x.Phase != "aborted" && !committed {
		return false
	}
	m, _, ok := x.Member(s.Document.Local, committed)
	return ok && m.ID == s.GroupID() && s.Document.Live(m.Source) && s.Document.Live(m.Target)
}

func (s PairState) CheckChange(intent string, c v2.Command) error {
	if !s.Committed || s.Retired || s.Outstanding || s.Selection != nil || s.Leader != nil || s.Pending != nil || s.Split.Digest != "" || s.ReviewedPlan != "" || !c.Valid() || c.Group != s.GroupID() || c.Revision != s.Document.Revision {
		return v1.ErrDenied
	}

	if t := s.Transition; t != nil {
		if !s.OriginalPairAssigned() {
			return v1.ErrDenied
		}
		if t.Phase == "prepared" && t.Command == c && t.Intent == intent {
			return nil
		}
		if t.Phase == "prepared" || slices.Contains(t.Used, c.ID) {
			return v1.ErrStale
		}
	}
	if c.Expected != s.Floor {
		return v1.ErrStale
	}
	if s.InputV4() {
		if intent == "session-v4" || intent == "rollback-v4" {
			return nil
		}
		return v1.ErrDenied
	}
	if intent == "upgrade-v4" {
		if t := s.Transition; t != nil && (t.Ledger.Swap != nil || len(t.Ledger.Groups) > 1) {
			return v1.ErrDenied
		}
		return nil
	}
	if !(intent == "upgrade" && !s.Modern() || (intent == "rollback" || intent == "session") && s.Modern()) {
		return v1.ErrStale
	}
	return nil
}
func (j *PairJournal) PrepareChange(intent string, c v2.Command) error {
	if j.lock == nil {
		return v1.ErrDenied
	}
	s := j.State()
	if err := s.CheckChange(intent, c); err != nil {
		return err
	}
	if s.Transition != nil && s.Transition.Phase == "prepared" {
		return nil
	}
	var name string
	switch intent {
	case "upgrade":
		name = "workspace-v1-before-upgrade.json"
	case "rollback":
		name = "workspace-v2-sealed.json"
	case "upgrade-v4":
		name = beforeInputV4
	case "rollback-v4":
		if _, err := j.previousInput(s); err != nil {
			return err
		}
		name = "input-v4-sealed.json"
	default:
		return v1.ErrDenied
	}
	if err := write(j.base, name, s); err != nil {
		return err
	}
	t := &Transition{Command: c, Intent: intent, Phase: "prepared"}
	if s.Transition != nil {
		t.Used = s.Transition.Used
	}
	if intent == "upgrade-v4" || intent == "rollback-v4" {
		t.PreviousSchema = s.InputBase()
	}
	t.Used = append(t.Used, c.ID)
	s.Transition = t
	s.Schema = v2.Schema
	if intent == "upgrade-v4" || intent == "rollback-v4" {
		s.Schema = InputTransitionSchema
	}
	s.Floor++
	return j.persist(s)
}
func (j *PairJournal) FinishChange(intent string, c v2.Command) error {
	s := j.State()
	t := s.Transition
	if t == nil || t.Phase != "prepared" || t.Command != c || t.Intent != intent {
		return v1.ErrStale
	}
	if intent == "rollback-v4" {
		return j.restoreInput(s, c)
	}
	if intent == "rollback" {
		var old PairState
		if err := read(j.base, "workspace-v1-before-upgrade.json", &old); err != nil {
			return err
		}
		if old.validate() != nil || old.Modern() || old.Outstanding || old.Digest != s.Digest || old.Operation != s.Operation || old.Document.Local != s.Document.Local || old.Stage != s.Stage || old.Plan != s.Plan || old.Floor >= s.Floor {
			return v1.ErrDenied
		}
		if err := write(j.base, "workspace-rollback-receipt.json", Transition{Command: c, Intent: intent, Phase: "done"}); err != nil {
			return err
		}
		s.Schema = old.Schema
		s.Transition = nil
	}
	t.Phase = "done"
	return j.persist(s)
}
func (j *PairJournal) ReserveGroup(c v2.Command, sending bool) error {
	return j.reserveInput(c, sending, nil, "session")
}
func (j *PairJournal) ReserveAllocation(c v2.Command, sending bool, a v2.Allocation) error {
	return j.reserveInput(c, sending, &a, "session")
}
func (j *PairJournal) reserveInput(c v2.Command, sending bool, a *v2.Allocation, intent string) error {
	s := j.State()
	if err := s.CheckChange(intent, c); err != nil {
		return err
	}
	src, dst := s.Document.Local, s.Document.Other()
	if !sending {
		src, dst = dst, src
	}
	s.Outstanding = true
	s.Sending = sending
	s.Floor++
	s.Transition = &Transition{PreviousSchema: s.Transition.PreviousSchema, Command: c, Intent: intent, Phase: "done", Used: append(s.Transition.Used, c.ID), Ledger: v2.Ledger{Groups: []v2.Group{{ID: c.Group, Source: src, Target: dst, Revision: c.Revision, Generation: s.Floor}}}}
	if a != nil {
		if !a.Matches(c, src, dst) {
			return v1.ErrDenied
		}
		t := s.Transition
		t.Intent = "multi-group"
		t.AllocationDigest = a.Digest()
		t.AllocationPort = a.Port
		t.Ledger.Groups = slices.Clone(a.Groups)
	}
	return j.persist(s)
}
func (j *PairJournal) ReleaseGroup(c v2.Command) error {
	s := j.State()
	if !s.Modern() || !s.Outstanding || s.Transition.Command != c {
		return v1.ErrStale
	}
	if s.Transition.Intent == "multi-group" || s.Transition.Intent == "swap" {
		current, e := ReadPairState(j.base)
		if e != nil || !current.Modern() || !current.Outstanding || current.Transition.Command != c || !slices.Equal(current.Transition.Ledger.Groups, s.Transition.Ledger.Groups) || current.Transition.AllocationDigest != s.Transition.AllocationDigest || current.Digest != s.Digest {
			return v1.ErrStale
		}
	}
	s.Outstanding = false
	s.Sending = false
	if s.Transition.Intent == "swap" {
		return j.persist(s)
	}
	for i, g := range s.Transition.Ledger.Groups {
		if g.ID == c.Group {
			s.Transition.Ledger.Groups[i].Released = true
		}
	}
	return j.persist(s)
}

// CompletedChange allows re-confirming the exact last decision after an
// interrupted final response, without performing a second mutation.
func (j *PairJournal) CompletedChange(intent string, c v2.Command) bool {
	s := j.state
	if !c.Valid() || c.Expected+1 != s.Floor || c.Revision != s.Document.Revision || c.Group != s.GroupID() || s.Outstanding || s.Retired || !s.Committed {
		return false
	}
	if intent == "rollback-v4" {
		var receipt v2.Command
		return !s.InputV4() && read(j.base, "input-v4-rollback.json", &receipt) == nil && receipt == c
	}
	if intent == "upgrade" || intent == "upgrade-v4" {
		return s.Modern() && s.Transition.Intent == intent && s.Transition.Command == c && s.Transition.Phase == "done"
	}
	if intent != "rollback" || s.Modern() {
		return false
	}
	var sealed Transition
	return read(j.base, "workspace-rollback-receipt.json", &sealed) == nil && sealed.Command == c && sealed.Intent == intent && sealed.Phase == "done"
}

// RecoverExchange records a previously agreed decision only. This cannot
// initiate a swap or authorize input. A full set of authenticated participant
// votes is required, including explicit release at the release barrier.
func (j *PairJournal) RecoverExchange(c v2.Command, phase string, votes map[string]v2.Vote) error {
	s := j.State()
	t := s.Transition
	if !s.Modern() || t == nil || t.AllocationDigest == "pending" || t.Command != c || t.Ledger.Swap == nil || j.lock == nil {
		return v1.ErrDenied
	}
	next, e := t.Ledger.RecoverWithMotion(c.ID, phase, s.Floor, c.Revision, votes, t.AllocationDigest)
	if e != nil {
		return e
	}
	if phase == t.Phase {
		return nil
	}
	t.Ledger = next
	t.Phase = phase
	return j.persist(s)
}
