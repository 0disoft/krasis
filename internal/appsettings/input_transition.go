package appsettings

import (
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

// The active pair file itself changes schema. An older reader must not
// mistake a separate transition receipt for permission to resume input.
const InputTransitionSchema = "krasis.input-transition/v1"
const beforeInputV4 = "input-before-v4.json"

func (s PairState) InputV4() bool { return s.Schema == InputTransitionSchema }
func (s PairState) InputBase() string {
	if s.InputV4() {
		return s.Transition.PreviousSchema
	}
	return s.Schema
}
func (j *PairJournal) ReserveInputV4(c v2.Command, sending bool) error {
	return j.reserveInput(c, sending, nil, "session-v4")
}

func (j *PairJournal) previousInput(s PairState) (PairState, error) {
	var old PairState
	if err := read(j.base, beforeInputV4, &old); err != nil {
		return PairState{}, err
	}
	if old.validate() != nil || old.Schema != s.InputBase() || !old.Committed || old.Retired || old.Outstanding ||
		old.Operation != s.Operation || old.Stage != s.Stage || old.Plan != s.Plan || old.Digest != s.Digest ||
		old.Document.Local != s.Document.Local || old.Floor >= s.Floor ||
		old.Pending != nil || old.Selection != nil || old.Leader != nil || old.ReviewedPlan != "" || old.Split.Digest != "" ||
		old.Transition != nil && (old.Transition.Phase != "done" || old.Transition.Ledger.Swap != nil || len(old.Transition.Ledger.Groups) > 1) {
		return PairState{}, v1.ErrDenied
	}
	return old, nil
}

func (j *PairJournal) restoreInput(s PairState, c v2.Command) error {
	old, err := j.previousInput(s)
	if err != nil {
		return err
	}
	// Keep the live document and monotone floor. Never resurrect a previous
	// reservation, even when rolling back to a completed v3 group.
	s.Schema = old.Schema
	if old.Modern() {
		s.Transition = &Transition{Intent: "upgrade", Phase: "done", Command: c, Used: s.Transition.Used}
	} else {
		s.Transition = nil
	}
	if err = write(j.base, "input-v4-rollback.json", c); err != nil {
		return err
	}
	return j.persist(s)
}
