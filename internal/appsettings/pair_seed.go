package appsettings

import (
	"slices"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// PairSeed is a one-time, pre-replacement geometry baseline. It never
// includes local migration plans, endpoint addresses or key material.
type PairSeed struct {
	Document v1.Document
	Floor    uint64
	History  []LayoutSnapshot
	Last     *LayoutDecision
}

func (s PairState) ReplacementSeed(change LayoutChange) (PairSeed, error) {
	if !s.Committed || s.Outstanding || s.Retired || change.Replacement.GrantOnly ||
		change.Replacement.Device != s.Document.Other() || change.Expected != s.Document.Revision {
		return PairSeed{}, v1.ErrDenied
	}
	if _, err := s.PreviewLayout(change); err != nil {
		return PairSeed{}, err
	}
	d := s.Document.Clone()
	d.Local = change.Replacement.Device
	d.Shortcuts = nil
	d.SourceRevision = 0
	for id, dev := range d.Devices {
		dev.Name, dev.Group, dev.Endpoints = "", "", nil
		d.Devices[id] = dev
	}
	return PairSeed{Document: d, Floor: s.Floor, History: slices.Clone(s.History), Last: s.copyLayouts().Last}, nil
}

// SeedReplacement is memory-only. Only the pending replacement transaction
// can persist this state, with all input fenced until the new keys commit.
func (j *PairJournal) SeedReplacement(seed PairSeed, change LayoutChange, stage uint64, operation, plan, peer string) error {
	if j.state.Stage != 0 || j.lock == nil || change.Replacement.GrantOnly ||
		seed.Document.Local != change.Replacement.Device || seed.Document.Revision != change.Expected {
		return v1.ErrDenied
	}
	if _, err := seed.Document.PairLayout(); err != nil {
		return err
	}
	d := seed.Document.Clone()
	other := d.Other()
	dev := d.Devices[other]
	dev.Key = peer
	d.Devices[other] = dev
	digest, err := d.PairDigest()
	if err != nil {
		return err
	}
	s := PairState{Schema: "krasis.pair-state/v1", Operation: operation, Plan: plan, Stage: stage, Digest: digest, Document: d, Floor: seed.Floor, History: seed.History, Last: seed.Last, Committed: true}
	if err = s.validate(); err != nil {
		return err
	}
	if _, err = s.PreviewLayout(change); err != nil {
		return err
	}
	j.state = s.copyLayouts()
	j.seedChange = &change
	return nil
}
