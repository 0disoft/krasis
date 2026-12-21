package residentagent

import (
	"github.com/0disoft/krasis/internal/appsettings"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// Never accept an independent overlay on top of a committed selection.
func (r PairRun) matchesSelection(active v1.Document, local string) bool {
	if h := r.Handoff; h != nil {
		if h.Source != active.Local || h.Plan.Local != local {
			return false
		}
		view, e := active.InputView(local)
		if e != nil {
			return false
		}
		digest, e := view.HandoffDigest()
		return e == nil && digest == h.Approved
	}
	if s := r.Split; s != nil {
		if len(s.Plan.Segments) != 2 || s.Plan.Source != active.Local {
			return false
		}
		screens := map[string]v1.Screen{s.Plan.Source: s.Plan.Screen}
		for _, part := range s.Plan.Segments {
			screens[part.Target] = part.Screen
		}
		from := s.Plan.Segments[0].Route.From
		plan, e := active.SelectedSplit(from.Display, from.Edge, screens)
		if e != nil {
			return false
		}
		digest, e := plan.Digest()
		return e == nil && digest == s.Approved
	}
	return true
}

// A selected route uses the existing selection peer fence. It must not
// overwrite the original pair document or install a second overlay receipt.
func commitRoute(j *appsettings.PairJournal, revision uint64, digest, peer string, floor uint64) error {
	state := j.State()
	if state.Selection != nil {
		return j.CommitForPeer(state.Digest, floor, peer)
	}
	return j.CommitSplit(revision, digest, peer, floor)
}
