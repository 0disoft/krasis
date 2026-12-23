package agent

import (
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
)

type linkPhase uint8

const (
	linkNormal linkPhase = iota
	linkDelayed
	linkConfirming
	linkExpired
)

// Only the ticker owner writes this history. A late local wakeup cannot
// count as multiple independent observations of remote silence.
type linkTrend struct {
	last  application.LeaseWatch
	phase linkPhase
	slow  int
}

func (t *linkTrend) sample(w application.LeaseWatch, now time.Time, late time.Duration, p LivenessPolicy) bool {
	if w.State != control.StateInboundActive && w.State != control.StateOutboundActive || w.Progress.IsZero() {
		*t = linkTrend{}
		return false
	}
	if w.SessionID != t.last.SessionID || w.State != t.last.State {
		*t = linkTrend{last: w}
	}
	step := p.HeartbeatInterval
	gap := now.Sub(w.Progress)
	prior := t.phase
	same := w == t.last
	if !same {
		if w.Progress.Sub(t.last.Progress) >= 2*step {
			t.slow = 4
		} else if t.slow > 0 {
			t.slow--
		}
	}
	t.last = w
	switch {
	case w.Sealed || gap >= p.PeerTimeout:
		t.phase = linkExpired
	case late >= step:
		t.phase = linkDelayed
		t.slow = 4
	case gap >= 3*step:
		t.phase = linkConfirming
	case gap >= 2*step || t.slow > 0:
		t.phase = linkDelayed
	default:
		t.phase = linkNormal
	}
	return w.State == control.StateInboundActive && same && prior == linkConfirming && t.phase == linkConfirming && gap >= p.PeerTimeout-step
}
