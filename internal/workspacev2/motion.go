package workspacev2

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// End is inclusive. Each run begins just after the preceding run. The
// unobserved suffix up to the opposite endpoint's Sent is canceled on release.
type MotionRun struct {
	End     uint64
	Applied bool
}
type MotionRelease struct {
	Device           string
	Generation, Sent uint64
	Received         []MotionRun
}

const MaxMotionRuns = 64

func (m MotionRelease) valid(device string, generation, sent uint64) bool {
	if m.Device != device || m.Generation != generation || len(m.Received) > MaxMotionRuns {
		return false
	}
	var last uint64
	for i, r := range m.Received {
		if r.End <= last || r.End > sent || i > 0 && m.Received[i-1].Applied == r.Applied {
			return false
		}
		last = r.End
	}
	return true
}

type MotionPair [2]MotionRelease

// MotionDigest commits both directions in allocation order, including
// the swap identity, old generations and exact proposed destinations.
func (x Exchange) MotionDigest(pairs [2]MotionPair) (string, bool) {
	if len(x.Before) != 2 || len(x.After) != 2 || !(Ledger{Groups: x.Before, Swap: &x}).Valid(x.After[0].Generation, x.Before[0].Revision) {
		return "", false
	}
	for i, g := range x.Before {
		a, b := pairs[i][0], pairs[i][1]
		if !a.valid(g.Source, g.Generation, b.Sent) || !b.valid(g.Target, g.Generation, a.Sent) {
			return "", false
		}
	}
	raw, err := json.Marshal(pairs)
	if err != nil {
		return "", false
	}
	proposal := x.Digest()
	digest := sha256.Sum256(append(proposal[:], raw...))
	return hex.EncodeToString(digest[:]), true
}

// Decisions for the original protocol retain their exact digest.
func (x Exchange) DecisionDigest(motion string) [32]byte {
	d := x.Digest()
	if motion == "" {
		return d
	}
	return sha256.Sum256(append(d[:], motion...))
}
