package appsettings

import (
	"math"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// LeaderVote survives process loss. The scope covers the roster, grants
// and revision. Floor also covers later input reservations.
type LeaderVote struct {
	Scope, Candidate, Target string
	Term                     uint64
}

func (s PairState) LeaderView() (v1.Document, string, error) {
	if !s.Committed || s.Pending != nil || s.Retired || s.Split.Peer != "" || s.Outstanding && !s.Sending {
		return v1.Document{}, "", v1.ErrDenied
	}
	if s.Selection == nil {
		return s.Document, s.Digest, nil
	}
	d, e := s.Selection.Current()
	if e != nil {
		return v1.Document{}, "", e
	}
	scope, e := d.HandoffDigest()
	return d, scope, e
}

func (s PairState) validLeader() bool {
	v := s.Leader
	if v == nil {
		return true
	}
	// An active receiver is allowed to have an outstanding reservation,
	// but cannot cast a further vote until its OS cleanup completes.
	s.Outstanding = false
	d, scope, e := s.LeaderView()
	members := d.Spaces[d.Active].Members
	_, local := members[s.Document.Local]
	_, leader := members[v.Candidate]
	_, target := members[v.Target]
	return e == nil && local && leader && target && v.Candidate != v.Target && scope == v.Scope && v.Term > 0 && v.Term <= s.Floor && v.Term < math.MaxUint64-2
}

// VoteLeader is called under the exclusive input lease after the entire
// roster has entered the release barrier. Never acknowledge a reused term.
func (j *PairJournal) VoteLeader(v LeaderVote) error {
	s := j.state
	if _, _, e := s.LeaderView(); e != nil || v.Term <= s.Floor {
		return v1.ErrStale
	}
	s.Leader = &v
	s.Floor = v.Term
	s.Outstanding, s.Sending = false, false
	if s.Selection != nil {
		r := *s.Selection
		r.Peer = ""
		if s.Document.Local == v.Candidate {
			r.Peer = v.Target
		} else if s.Document.Local == v.Target {
			r.Peer = v.Candidate
		}
		s.Selection = &r
	}
	if !s.validLeader() {
		return v1.ErrDenied
	}
	return j.save(s)
}

// DisableLeaderRecovery is an explicit local rollback after clean release.
// Retain the maximum term even when returning to reviewed pair operation.
func (j *PairJournal) DisableLeaderRecovery() error {
	s := j.state
	if s.Outstanding || s.Leader == nil {
		return v1.ErrDenied
	}
	s.Leader = nil
	return j.save(s)
}
