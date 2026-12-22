package residentagent

import (
	"sync/atomic"
	"time"
)

const (
	productHeartbeatInterval = 250 * time.Millisecond
	productPeerTimeout       = 2 * time.Second
)

// Sampling never owns the lease. Only authenticated heartbeat observations
// enter here, and only the file scheduler reads the result.
type heartbeatPressure struct {
	latest atomic.Pointer[heartbeatSample]
}

type heartbeatSample struct {
	session            string
	received, timeSent time.Time
	slow               bool
	steady             int
}

func (p *heartbeatPressure) observe(session string, at time.Time, received bool) {
	if session == "" || at.IsZero() {
		return
	}
	for {
		prev := p.latest.Load()
		next := heartbeatSample{session: session, received: at}
		if prev != nil && prev.session != session && (at.Before(prev.received) || at.Before(prev.timeSent)) {
			return
		}
		if prev != nil && prev.session == session {
			next = *prev
			if received {
				gap := at.Sub(prev.received)
				if gap <= 0 {
					return
				}
				next.received = at
				switch {
				case gap >= 2*productHeartbeatInterval:
					next.slow = true
					next.steady = 0
				case gap < 150*time.Millisecond || gap > 350*time.Millisecond:
					next.steady = 0
				case next.slow:
					next.steady++
					if next.steady >= 4 {
						next.slow = false
					}
				}
			}
		}
		if !received {
			if !at.After(next.timeSent) {
				return
			}
			next.timeSent = at
		}
		if p.latest.CompareAndSwap(prev, &next) {
			return
		}
	}
}

func (p *heartbeatPressure) yielding(now time.Time) bool {
	v := p.latest.Load()
	if v == nil {
		return false
	}
	gap := now.Sub(v.received)
	// Ignore an idle/retired lease. A current sender can reveal a missing
	// heartbeat before the next receipt or the hard watchdog deadline.
	sinceSend := now.Sub(v.timeSent)
	missing := gap >= 3*productHeartbeatInterval && sinceSend >= 0 && sinceSend < 2*productHeartbeatInterval
	return gap >= 0 && gap < productPeerTimeout && (v.slow || missing)
}

func (o *Operations) yieldFileTraffic() bool {
	p := o.heartbeatPressure.Load()
	return p != nil && p.yielding(time.Now())
}
