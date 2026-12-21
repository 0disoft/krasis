package appsettings

import v1 "github.com/0disoft/krasis/internal/workspacev1"

// The primary pair owns one input slot and a monotonic term across all
// branches. A lost release can only be reconciled by that same peer.
type SplitReceipt struct {
	Revision     uint64
	Digest, Peer string
}

func (j *PairJournal) CommitSplit(revision uint64, digest, peer string, floor uint64) error {
	s := j.state
	if s.Pending != nil || s.Retired || s.Stage == 0 || revision == 0 || !v1.ValidHex(digest, 64) || !v1.ValidHex(peer, 32) ||
		floor < s.Floor || floor >= ^uint64(0)-1 || s.Outstanding && (!s.Sending || s.Split.Peer != peer) ||
		revision < s.Split.Revision || revision == s.Split.Revision && digest != s.Split.Digest {
		return v1.ErrStale
	}
	s.Split = SplitReceipt{revision, digest, peer}
	s.Committed, s.Outstanding, s.Sending = true, false, false
	s.Floor = floor
	return j.save(s)
}
