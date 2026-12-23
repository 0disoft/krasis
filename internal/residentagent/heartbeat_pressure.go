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
// affect the gap estimate. Local pressure expires even without another pulse.
type heartbeatPressure struct {
	recovering atomic.Bool
	latest     atomic.Pointer[heartbeatSample]
	localUntil atomic.Pointer[time.Time]
	delay      atomic.Pointer[inputDelay]
}

type inputDelay struct {
	first, last time.Time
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
				case gap < 100*time.Millisecond || gap > 350*time.Millisecond:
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

// Skip repeated writes on the input path. A persistent overload refreshes
// this monotonic deadline at most once a second.
func (p *heartbeatPressure) busy(at time.Time) {
	for {
		prev := p.localUntil.Load()
		if prev != nil && prev.Sub(at) > time.Second {
			return
		}
		until := at.Add(2 * time.Second)
		if p.localUntil.CompareAndSwap(prev, &until) {
			return
		}
	}
}

func (p *heartbeatPressure) yielding(now time.Time) bool {
	if until := p.localUntil.Load(); until != nil && now.Before(*until) {
		return true
	}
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

// An expiring local pressure signal may shorten one existing timer. It never
// creates another dialer or waits for load to subside before attempting a dial.
func (p *heartbeatPressure) recentRetry(now time.Time) time.Duration {
	const ceiling = 750 * time.Millisecond
	if until := p.localUntil.Load(); until != nil && now.Before(*until) {
		return min(ceiling, max(50*time.Millisecond, until.Sub(now)))
	}
	return ceiling
}

// Keep UI evidence separate from immediate background throttling. A burst
// of queued moves behind one slow call should count as a single observation.
// Sample at most ten times per second even under continuous load.
func (p *heartbeatPressure) slowInput(at time.Time) {
	for {
		prev := p.delay.Load()
		first := at
		if prev != nil {
			gap := at.Sub(prev.last)
			if gap < 100*time.Millisecond {
				return
			}
			if gap <= 750*time.Millisecond {
				first = prev.first
			}
		}
		if p.delay.CompareAndSwap(prev, &inputDelay{first, at}) {
			return
		}
	}
}

func (p *heartbeatPressure) phase(now time.Time) string {
	if p != nil {
		if p.recovering.Load() {
			return "INPUT_RECOVERY"
		}
		if s := p.delay.Load(); s != nil && s.last.Sub(s.first) >= 300*time.Millisecond &&
			!now.Before(s.last) && now.Sub(s.last) < time.Second {
			return "DELAYED"
		}
	}
	return ""
}
