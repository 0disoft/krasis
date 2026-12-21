package appsettings

import (
	"slices"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

const (
	SelectionPrepared  = "prepared"
	SelectionCommit    = "commit"
	SelectionAbort     = "abort"
	SelectionApplied   = "applied"
	SelectionCancelled = "cancelled"
)

type SelectionRecord struct {
	Peer   string `json:"peer,omitempty"`
	Change v1.Selection
	Digest string
	Phase  string
}

func (r SelectionRecord) Current() (v1.Document, error) {
	d := r.Change.Before.Clone()
	switch r.Phase {
	case SelectionApplied:
		d.Active = r.Change.Target
		d.Revision++
	case SelectionCancelled:
	default:
		return v1.Document{}, v1.ErrDenied
	}
	return d, d.Validate()
}

func (s PairState) validSelection() bool {
	r := s.Selection
	if r == nil {
		return true
	}
	hash, err := r.Change.Digest()
	if err != nil || hash != r.Digest || s.Retired || !s.Committed || s.Pending != nil ||
		!slices.Contains(r.Change.Members(), s.Document.Local) || r.Change.Before.Devices[s.Document.Local].Key != s.Document.Devices[s.Document.Local].Key {
		return false
	}
	switch r.Phase {
	case SelectionCommit, SelectionAbort:
		return !s.Outstanding && s.Document.Local == r.Change.Before.Local
	case SelectionPrepared:
		return !s.Outstanding
	case SelectionApplied, SelectionCancelled:
		if r.Peer == "" {
			return !s.Outstanding
		}
		d, e := r.Current()
		_, local := d.Spaces[d.Active].Members[s.Document.Local]
		_, remote := d.Spaces[d.Active].Members[r.Peer]
		return e == nil && local && remote && r.Peer != s.Document.Local
	}
	return false
}

// PrepareSelection shares the input and object journal lock. A missing
// release or unfinished layout is never equivalent to a vote.
func (j *PairJournal) PrepareSelection(change v1.Selection) error {
	s := j.state
	digest, err := change.Digest()
	if err != nil || s.Outstanding || s.Pending != nil || s.Retired || s.Stage == 0 {
		return v1.ErrDenied
	}
	if r := s.Selection; r != nil {
		if r.Digest == digest {
			return nil
		}
		current, e := r.Current()
		if e != nil || change.Attempt <= r.Change.Attempt || current.Local != change.Before.Local {
			return v1.ErrStale
		}
		old, e := current.HandoffDigest()
		next, e2 := change.Before.HandoffDigest()
		if e != nil || e2 != nil || old != next {
			return v1.ErrStale
		}
	} else if s.Document.Local == change.Before.Local {
		if !s.Committed || change.Before.Active != s.Document.Active || change.Before.Revision != s.Document.Revision {
			return v1.ErrStale
		}
		original, e := change.Before.Project(s.Document)
		if e != nil {
			return e
		}
		hash, e := original.PairDigest()
		if e != nil || hash != s.Digest {
			return v1.ErrDenied
		}
	}
	change.Before = change.Before.Clone()
	s.Selection = &SelectionRecord{Change: change, Digest: digest, Phase: SelectionPrepared}
	s.Committed = true
	return j.save(s)
}

func (j *PairJournal) SetSelection(digest, phase string) error {
	s := j.state
	if s.Selection == nil || s.Selection.Digest != digest || s.Outstanding {
		return v1.ErrStale
	}
	r := *s.Selection
	if r.Phase == phase {
		return nil
	}
	leader := r.Change.Before.Local == s.Document.Local
	switch phase {
	case SelectionCommit, SelectionAbort:
		if !leader || r.Phase != SelectionPrepared {
			return v1.ErrDenied
		}
	case SelectionApplied, SelectionCancelled:
		expected := SelectionPrepared
		if leader {
			expected = SelectionCommit
			if phase == SelectionCancelled {
				expected = SelectionAbort
			}
		}
		if r.Phase != expected {
			return v1.ErrDenied
		}
	default:
		return v1.ErrInvalid
	}
	r.Phase = phase
	s.Selection = &r
	return j.save(s)
}
