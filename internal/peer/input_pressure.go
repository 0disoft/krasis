package peer

import (
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

// One direction publishes local queue pressure, the other consumes only
// accepted heartbeats for the currently active outbound session.
type inputPressure struct {
	busy   atomic.Bool
	remote atomic.Pointer[motionHint]
}

type motionHint struct {
	session string
	at      time.Time
}

func (p *inputPressure) observe(id string, busy bool) {
	if busy {
		p.remote.Store(&motionHint{id, time.Now()})
	} else {
		p.remote.Store(nil)
	}
}

func (s *OutboundActionSink) MotionPressure() bool {
	p := s.Coordinator.pressure
	if p == nil {
		return false
	}
	h := p.remote.Load()
	if h == nil || time.Since(h.at) >= 500*time.Millisecond {
		return false
	}
	watch := s.Runtime.LeaseWatch()
	return !watch.Sealed && watch.State == control.StateOutboundActive && watch.SessionID == h.session
}
