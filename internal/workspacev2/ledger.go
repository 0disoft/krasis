// Package workspacev2 defines the exclusive device ledger. A durable record
// never substitutes for the live peer and OS release checks.
package workspacev2

import (
	"crypto/sha256"
	"encoding/json"
	"slices"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

const Schema = "krasis.workspace/v2"

type Command struct {
	Group    string `json:"group"`
	Expected uint64 `json:"expected"`
	Revision uint64 `json:"revision"`
	ID       string `json:"id"`
}

func (c Command) Valid() bool {
	return v1.ValidHex(c.Group, 32) && v1.ValidHex(c.ID, 32) && c.Expected > 0 && c.Expected < ^uint64(0)-2 && c.Revision > 0
}

type Group struct {
	ID, Source, Target   string
	Generation, Revision uint64
	Released             bool
}
type Exchange struct {
	ID, Phase     string
	Before, After []Group
}
type Ledger struct {
	Groups []Group
	Swap   *Exchange
}

func (l Ledger) Clone() Ledger {
	l.Groups = slices.Clone(l.Groups)
	if l.Swap != nil {
		x := *l.Swap
		x.Before = slices.Clone(x.Before)
		x.After = slices.Clone(x.After)
		l.Swap = &x
	}
	return l
}
func validGroups(gs []Group, floor, rev uint64) bool {
	devices, ids := map[string]bool{}, map[string]bool{}
	for _, g := range gs {
		if !v1.ValidHex(g.ID, 32) || ids[g.ID] || g.Generation == 0 || g.Generation > floor || g.Revision != rev {
			return false
		}
		ids[g.ID] = true
		for _, d := range []string{g.Source, g.Target} {
			if !v1.ValidHex(d, 32) || devices[d] {
				return false
			}
			devices[d] = true
		}
	}
	return true
}
func (l Ledger) Valid(floor, rev uint64) bool {
	if floor == 0 || rev == 0 || !validGroups(l.Groups, floor, rev) {
		return false
	}
	x := l.Swap
	if x == nil {
		return true
	}
	if !v1.ValidHex(x.ID, 32) || len(x.Before) < 2 || len(x.After) != len(x.Before) || !validGroups(x.Before, floor, rev) || !validGroups(x.After, floor, rev) {
		return false
	}
	devices := map[string]bool{}
	sources := map[string]string{}
	targets := map[string]string{}
	for _, g := range x.Before {
		if g.Generation >= floor || g.Released {
			return false
		}
		devices[g.Source] = true
		devices[g.Target] = true
		sources[g.ID] = g.Source
		targets[g.ID] = g.Target
	}
	for _, g := range x.After {
		if g.Generation != floor || g.Released || sources[g.ID] != g.Source || targets[g.ID] == g.Target || !devices[g.Source] || !devices[g.Target] {
			return false
		}
	}
	switch x.Phase {
	case "prepared":
		return slices.Equal(l.Groups, x.Before)
	case "committed":
		return slices.Equal(l.Groups, x.After)
	case "released", "aborted":
		return slices.Equal(l.Groups, released(x.Before))
	}
	return false
}
func released(gs []Group) []Group {
	out := slices.Clone(gs)
	for i := range out {
		out[i].Released = true
	}
	return out
}

// advance consumes a decision already confirmed by every participant. Abort
// cannot restore an old lease. Missing release evidence freezes the exchange.
func (l Ledger) advance(id, phase string, floor, rev uint64, allReleased bool) (Ledger, error) {
	if !l.Valid(floor, rev) || l.Swap == nil || l.Swap.ID != id {
		return l, v1.ErrDenied
	}
	x := l.Swap
	if x.Phase == phase {
		return l, nil
	}
	n := l.Clone()
	switch {
	case x.Phase == "prepared" && allReleased && (phase == "released" || phase == "aborted"):
		n.Groups = released(x.Before)
	case x.Phase == "released" && phase == "committed":
		n.Groups = slices.Clone(x.After)
	case x.Phase == "released" && phase == "aborted":
	default:
		return l, v1.ErrDenied
	}
	n.Swap.Phase = phase
	return n, nil
}

type Vote struct {
	Digest   [32]byte
	Phase    string
	Released bool
}

// Digest excludes local progress, so a restarted participant can catch up
// without accepting a new proposal that reuses the transaction identifier.
func (x Exchange) Digest() [32]byte {
	x.Phase = ""
	data, _ := json.Marshal(x)
	return sha256.Sum256(data)
}
func (l Ledger) Recover(id, phase string, floor, rev uint64, votes map[string]Vote) (Ledger, error) {
	return l.RecoverWithMotion(id, phase, floor, rev, votes, "")
}
func (l Ledger) RecoverWithMotion(id, phase string, floor, rev uint64, votes map[string]Vote, motion string) (Ledger, error) {
	x := l.Swap
	if !l.Valid(floor, rev) || x == nil || x.ID != id || len(votes) != 2*len(x.Before) {
		return l, v1.ErrDenied
	}
	if motion != "" && !v1.ValidHex(motion, 64) {
		return l, v1.ErrDenied
	}
	want := Vote{x.DecisionDigest(motion), phase, true}
	for _, g := range x.Before {
		if votes[g.Source] != want || votes[g.Target] != want {
			return l, v1.ErrDenied
		}
	}
	return l.advance(id, phase, floor, rev, true)
}
