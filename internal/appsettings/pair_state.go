package appsettings

import (
	"encoding/json"
	"errors"
	"os"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

const pairStateName = "workspace-v1-pair.json"

// A prepared or committed record alone is never authority to start input.
// Open holds a process-wide file lease through the final OS release.
type PairState struct {
	Transition              *Transition      `json:"transition,omitempty"`
	Leader                  *LeaderVote      `json:"leaderVote,omitempty"`
	Selection               *SelectionRecord `json:"selection,omitempty"`
	Split                   SplitReceipt     `json:"split,omitzero"`
	ReviewedPlan            string           `json:"reviewedPlan,omitempty"`
	PendingPlan             string           `json:"pendingPlan,omitempty"`
	History                 []LayoutSnapshot `json:"layoutHistory,omitempty"`
	Pending                 *LayoutDecision  `json:"pendingLayout,omitempty"`
	Last                    *LayoutDecision  `json:"lastLayout,omitempty"`
	Schema                  string
	Operation, Plan, Digest string
	Stage, Floor            uint64
	Document                v1.Document
	Committed, Outstanding  bool
	Sending, Retired        bool
}

func (s PairState) CurrentPlan() string {
	if s.ReviewedPlan != "" {
		return s.ReviewedPlan
	}
	return s.Plan
}

type PairJournal struct {
	seedChange *LayoutChange
	base       string
	lock       *PreferencesLease
	state      PairState
}

func OpenPairJournal(base string) (*PairJournal, error) {
	l, err := lockDocument(base, ".workspace-v1-pair.lock")
	if err != nil {
		return nil, err
	}
	j := &PairJournal{base: base, lock: l}
	j.state, err = ReadPairState(base)
	if errors.Is(err, os.ErrNotExist) {
		j.state = PairState{}
		return j, nil
	}

	if err != nil {
		l.Close()
		return nil, err
	}
	return j, nil
}

func ReadPairState(base string) (PairState, error) {
	var state PairState
	if err := read(base, pairStateName, &state); err != nil {
		return PairState{}, err
	}
	if err := state.validate(); err != nil {
		return PairState{}, err
	}
	return state, nil
}

func LegacyInputAllowed(base string) bool {
	if base == "" {
		return true
	}
	s, err := ReadPairState(base)
	if err == nil {
		return s.Retired
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	// A regular file cannot contain a workspace. Preserve the legacy
	// connection-without-persistence path, but reject corrupt journals.
	info, statErr := os.Lstat(base)
	return statErr == nil && info.Mode().IsRegular()
}

func (j *PairJournal) Close() error {
	l := j.lock
	j.lock = nil
	return l.Close()
}

func (j *PairJournal) State() PairState {
	s := j.state
	if s.Transition != nil {
		t := *s.Transition
		t.Ledger = t.Ledger.Clone()
		t.Used = append([]string(nil), t.Used...)
		s.Transition = &t
	}
	if s.Leader != nil {
		v := *s.Leader
		s.Leader = &v
	}
	s.Document = s.Document.Clone()
	if s.Selection != nil {
		r := *s.Selection
		r.Change.Before = r.Change.Before.Clone()
		s.Selection = &r
	}
	return s.copyLayouts()
}

func (s PairState) validate() error {
	digest, err := s.Document.PairDigest()
	if err != nil || !s.validTransition() || s.Digest != digest ||
		!v1.ValidHex(s.Operation, 32) || !v1.ValidHex(s.Plan, 64) || s.Stage == 0 || s.Floor == 0 ||
		s.Outstanding && (!s.Committed || s.Retired) || s.Sending && !s.Outstanding {
		return errInvalidDocument
	}
	if s.Split != (SplitReceipt{}) && (!s.Committed || s.Split.Revision == 0 || !v1.ValidHex(s.Split.Digest, 64) || s.Split.Peer != "" && !v1.ValidHex(s.Split.Peer, 32)) {
		return errInvalidDocument
	}
	if !s.validSelection() || !s.validLeader() {
		return errInvalidDocument
	}
	return s.validateLayouts()
}

func (j *PairJournal) save(s PairState) error {
	if j.state.Modern() || s.Modern() {
		return v1.ErrDenied
	}
	return j.persist(s)
}
func (j *PairJournal) persist(s PairState) error {
	if j.seedChange != nil && (s.Pending == nil || s.Pending.Change != *j.seedChange || s.PendingPlan == "") {
		return v1.ErrDenied
	}
	if j.lock == nil || s.validate() != nil {
		return errInvalidDocument
	}
	b, err := json.Marshal(s)
	if err != nil || len(b) > previewLimit {
		return errInvalidDocument
	}
	if err = write(j.base, pairStateName, s); err != nil {
		return err
	}
	j.state = s
	j.seedChange = nil
	return nil
}

func (j *PairJournal) Prepare(operation, plan string, stage uint64, d v1.Document) error {
	digest, err := d.PairDigest()
	if err != nil {
		return err
	}
	lease, err := LockPreferences(j.base)
	if err != nil {
		return err
	}
	defer lease.Close()
	sourcePlan := plan
	if !j.state.Retired && j.state.Stage != 0 {
		sourcePlan = j.state.Plan
	}
	staged, err := ReadStage(j.base)
	if err != nil {
		return err
	}
	if staged.Proposal == nil || staged.Revision != stage || staged.Request.Plan != sourcePlan {
		return v1.ErrStale
	}
	prior := j.state
	if prior.Retired {
		if stage <= prior.Stage || operation == prior.Operation {
			return v1.ErrStale
		}
		return j.save(PairState{Schema: "krasis.pair-state/v1", Operation: operation, Plan: plan, Stage: stage, Digest: digest, Document: d.Clone(), Floor: prior.Floor})
	}
	if prior.Pending != nil || prior.Outstanding && !prior.Sending {
		return v1.ErrDenied
	}
	if prior.Stage != 0 {
		if prior.Operation != operation || prior.Stage != stage || prior.CurrentPlan() != plan || prior.Digest != digest || prior.Document.Local != d.Local {
			return v1.ErrStale
		}
		return nil
	}
	return j.save(PairState{Schema: "krasis.pair-state/v1", Operation: operation, Plan: plan, Stage: stage, Digest: digest, Document: d.Clone(), Floor: 1})
}

// Commit records a matching authenticated prepare. No old term may be reused
// even if the other endpoint never receives our response.
func (j *PairJournal) Commit(digest string, floor uint64) error {
	return j.CommitForPeer(digest, floor, "")
}

func (j *PairJournal) CommitForPeer(digest string, floor uint64, peer string) error {
	s := j.state
	if s.Selection != nil {
		if peer == "" || s.Outstanding && s.Selection.Peer != peer {
			return v1.ErrDenied
		}
		if _, err := s.Selection.Current(); err != nil {
			return err
		}
		rec := *s.Selection
		rec.Peer = peer
		s.Selection = &rec
	}
	if s.Outstanding && s.Split.Peer != "" || s.Pending != nil || s.Digest != digest || floor < s.Floor || floor >= ^uint64(0)-1 || s.Retired || s.Outstanding && !s.Sending {
		return v1.ErrStale
	}
	// The remote prepare is also a fresh release barrier: a receiver
	// cannot prepare until its previous OS cleanup is durable.
	s.Outstanding, s.Sending = false, false
	s.Split.Peer = ""
	s.Committed = true
	s.Floor = floor
	return j.save(s)
}

func (j *PairJournal) Reserve(term uint64, sending bool) error {
	s := j.state
	if s.Pending != nil || s.Retired || !s.Committed || s.Outstanding || term != s.Floor+1 || term == 0 || term == ^uint64(0) {
		return v1.ErrDenied
	}
	s.Floor = term
	s.Outstanding = true
	s.Sending = sending
	return j.save(s)
}

func (j *PairJournal) Released(term uint64) error {
	s := j.state
	if !s.Outstanding || term != s.Floor {
		return v1.ErrStale
	}
	s.Outstanding = false
	s.Sending = false
	return j.save(s)
}

// Retire only follows an authenticated bilateral withdrawal or cancellation
// of a never-committed local proposal. Keep the term and operation tombstone.
func (j *PairJournal) Retire(operation string, stage uint64) error {
	s := j.state
	if s.Pending != nil || s.Operation != operation || s.Stage != stage || s.Outstanding || s.Retired {
		return v1.ErrDenied
	}
	// No layout is reusable across retirement. Keep the final document
	// and term, but omit extension fields so the 1.0 reader can load the
	// tombstone during a coordinated downgrade.
	s.History, s.Last = nil, nil
	s.Split = SplitReceipt{}
	s.Retired = true
	return j.save(s)
}
