package appsettings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

const layoutHistoryLimit = 16

type LayoutSnapshot struct {
	Revision uint64
	Layout   v1.PairLayout
}

// Exactly one of Restore and Edit is populated. Expected is the active
// topology revision, never the independent staging receipt revision.
type LayoutChange struct {
	Operation         string
	Expected, Restore uint64
	Edit              v1.PairLayout
}

type LayoutDecision struct {
	Change        LayoutChange
	Before, After string
}

func (x LayoutDecision) Digest() string {
	data, _ := json.Marshal(x)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s PairState) LayoutAt(revision uint64) (v1.PairLayout, error) {
	if !s.Committed || s.Retired {
		return v1.PairLayout{}, v1.ErrDenied
	}
	if revision == s.Document.Revision {
		return s.Document.PairLayout()
	}
	for _, snap := range s.History {
		if snap.Revision == revision {
			return snap.Layout, nil
		}
	}
	return v1.PairLayout{}, v1.ErrStale
}

func (s PairState) propose(c LayoutChange) (v1.Document, LayoutDecision, error) {
	if !s.Committed || s.Retired || s.Outstanding || !v1.ValidHex(c.Operation, 32) || c.Operation == s.Operation {
		return v1.Document{}, LayoutDecision{}, v1.ErrDenied
	}
	if c.Expected != s.Document.Revision || s.Last != nil && s.Last.Change.Operation == c.Operation {
		return v1.Document{}, LayoutDecision{}, v1.ErrStale
	}
	layout := c.Edit
	if c.Restore != 0 {
		if layout != (v1.PairLayout{}) || c.Restore >= c.Expected {
			return v1.Document{}, LayoutDecision{}, v1.ErrInvalid
		}
		var err error
		layout, err = s.LayoutAt(c.Restore)
		if err != nil {
			return v1.Document{}, LayoutDecision{}, err
		}
	}
	next, err := s.Document.WithLayout(c.Expected, layout)
	if err != nil {
		return v1.Document{}, LayoutDecision{}, err
	}
	digest, err := next.PairDigest()
	return next, LayoutDecision{Change: c, Before: s.Digest, After: digest}, err
}

// A peer that committed just before a disconnect must be able to replay
// the identical receipt without applying the change a second time.
func (s PairState) PreviewLayout(c LayoutChange) (LayoutDecision, error) {
	if s.Retired || s.Outstanding || !s.Committed {
		return LayoutDecision{}, v1.ErrDenied
	}
	if s.Pending != nil && s.Pending.Change != c {
		return LayoutDecision{}, v1.ErrStale
	}
	if s.Last != nil && s.Last.Change == c {
		return *s.Last, nil
	}
	_, x, err := s.propose(c)
	return x, err
}

func (j *PairJournal) PrepareLayout(x LayoutDecision) error {
	s := j.state
	expected, err := s.PreviewLayout(x.Change)
	if err != nil {
		return err
	}
	if expected != x {
		return v1.ErrStale
	}
	if s.Pending != nil || s.Last != nil && *s.Last == x {
		return nil
	}
	s.Pending = &x
	return j.save(s)
}

func (j *PairJournal) CommitLayout(x LayoutDecision) error {
	s := j.state
	if s.Pending == nil {
		if s.Last != nil && *s.Last == x && !s.Retired && !s.Outstanding {
			return nil
		}
		return v1.ErrStale
	}
	next, expected, err := s.propose(x.Change)
	if err != nil {
		return err
	}
	if expected != x || *s.Pending != x {
		return v1.ErrStale
	}
	old, err := s.Document.PairLayout()
	if err != nil {
		return err
	}
	history := append([]LayoutSnapshot{{s.Document.Revision, old}}, s.History...)
	s.History = history[:min(len(history), layoutHistoryLimit)]
	s.Document, s.Digest, s.Last, s.Pending = next, x.After, &x, nil
	return j.save(s)
}

func (s PairState) validateLayouts() error {
	if s.Retired && len(s.History) == 0 && s.Last == nil && s.Pending == nil {
		return nil
	}
	if uint64(len(s.History)) != min(s.Document.Revision-1, layoutHistoryLimit) ||
		(s.Last == nil) != (len(s.History) == 0) {
		return errInvalidDocument
	}
	if s.Last != nil {
		if !s.Committed || s.Last.After != s.Digest || s.Last.Change.Expected != s.Document.Revision-1 ||
			!v1.ValidHex(s.Last.Change.Operation, 32) || !v1.ValidHex(s.Last.Before, 64) {
			return errInvalidDocument
		}
	}
	for i, h := range s.History {
		if h.Revision != s.Document.Revision-uint64(i)-1 {
			return errInvalidDocument
		}
	}
	if s.Pending != nil {
		_, x, err := s.propose(s.Pending.Change)
		if err != nil || x != *s.Pending {
			return errInvalidDocument
		}
	}
	return nil
}

func (s PairState) copyLayouts() PairState {
	s.History = slices.Clone(s.History)
	if s.Pending != nil {
		x := *s.Pending
		s.Pending = &x
	}
	if s.Last != nil {
		x := *s.Last
		s.Last = &x
	}
	return s
}
