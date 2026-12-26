package workspacev2

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Allocation fixes both pairs for a single reviewed run. Generations are
// local to each pair. Release evidence is never imported from another pair.
type Allocation struct {
	Groups []Group `json:"groups"`
	Port   uint16  `json:"port"`
}

func (a Allocation) Valid(c Command) bool {
	if !c.Valid() || len(a.Groups) != 2 || a.Port < 1024 || a.Port == 65535 || !validGroups(a.Groups, ^uint64(0)-2, c.Revision) {
		return false
	}
	found := false
	for _, g := range a.Groups {
		if g.Released || g.Generation < 2 {
			return false
		}
		if g.ID == c.Group {
			found = g.Generation == c.Expected+1
		}
	}
	return found
}

func (a Allocation) Digest() string {
	b, _ := json.Marshal(a)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (a Allocation) Matches(c Command, source, target string) bool {
	if !a.Valid(c) {
		return false
	}
	for _, g := range a.Groups {
		if g.ID == c.Group {
			return g.Source == source && g.Target == target
		}
	}
	return false
}
