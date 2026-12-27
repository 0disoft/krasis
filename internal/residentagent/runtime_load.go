package residentagent

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/productlog"
)

// Session callbacks only touch atomics. The diagnostic loop exclusively owns
// the windows. Detaching the pointer at termination keeps a fast reconnect
// from overwriting the queued failure's history.
type sessionLoad struct {
	tick, gate, write, receive, depth, residence, injection, dispatch atomic.Int64
	sent, received                                                    atomic.Uint64
	begin                                                             int64
	windows                                                           [productlog.LoadLimit]productlog.LoadWindow
	next, count                                                       int
	gc, scheduler                                                     uint8
}

func (d *runtimeDiagnostics) ObserveInputQueueDepth(depth int) {
	if depth >= 16 {
		d.pressure.busy(time.Now())
	}
	if l := d.load.Load(); l != nil {
		observeMaximum(&l.depth, int64(depth))
	}
}

const inputDelayThreshold = 30 * time.Millisecond

func (d *runtimeDiagnostics) ObserveQueuedInputDelay(wait time.Duration) {
	if d.inputWait != nil {
		d.inputWait.record((wait + time.Microsecond - 1).Microseconds())
	}
	if wait >= inputDelayThreshold {
		d.pressure.slowInput(time.Now())
	}
}

func (d *runtimeDiagnostics) ObserveInputQueueWait(wait time.Duration) {
	if wait >= inputDelayThreshold {
		d.pressure.busy(time.Now())
	}
	if l := d.load.Load(); l != nil {
		observeMaximum(&l.residence, wait.Microseconds())
	}
}

func (d *runtimeDiagnostics) observePulse(leg *heartbeatProgressLeg, stage peer.HeartbeatStage, send bool) {
	if stage < peer.HeartbeatComplete {
		return
	}
	l := d.load.Load()
	if l == nil {
		return
	}
	p := leg.snapshot()
	if send {
		if p.Measured&3 == 3 {
			observeMaximum(&l.gate, p.Micros[1]-p.Micros[0])
		}
		if p.Measured == 15 {
			observeMaximum(&l.write, p.Micros[3]-p.Micros[2])
		}
		if p.Outcome == 1 {
			l.sent.Add(1)
		}
	} else if p.Measured&9 == 9 {
		observeMaximum(&l.receive, p.Micros[3]-p.Micros[0])
	}
}

// Zero means no observed event. Buckets 1..6 use the same upper bounds
// as aggregateHistogram. A peak bucket is not an exact pause duration.
func peakBucket(hist [6]uint64) uint8 {
	for i := len(hist) - 1; i >= 0; i-- {
		if hist[i] > 0 {
			return uint8(i + 1)
		}
	}
	return 0
}

func (l *sessionLoad) sample(w productlog.GCWindow, host productlog.HostLoad) {
	if l == nil || w.EndMicros <= l.begin {
		return
	}
	if w.BeginMicros >= l.begin {
		l.gc = max(l.gc, peakBucket(w.GCPauses))
		l.scheduler = max(l.scheduler, peakBucket(w.Runnable))
	}
	if w.EndMicros-l.begin >= 1_000_000 {
		l.finish(w.EndMicros, host)
	}
}

func (l *sessionLoad) finish(end int64, host productlog.HostLoad) {
	if end <= l.begin {
		return
	}
	if host.AtMicros > end || end-host.AtMicros > 2_000_000 {
		host = productlog.HostLoad{}
	}
	l.windows[l.next] = productlog.LoadWindow{
		Begin: l.begin, End: end, Host: host, GC: l.gc, Scheduler: l.scheduler,
		Tick: l.tick.Swap(0), Gate: l.gate.Swap(0), Write: l.write.Swap(0), Receive: l.receive.Swap(0),
		Sent: l.sent.Swap(0), Received: l.received.Swap(0), Depth: l.depth.Swap(0), Residence: l.residence.Swap(0),
		Injection: l.injection.Swap(0), Dispatch: l.dispatch.Swap(0),
	}
	l.begin, l.gc, l.scheduler = end, 0, 0
	l.next = (l.next + 1) % len(l.windows)
	l.count = min(l.count+1, len(l.windows))
}

func (l *sessionLoad) snapshot(end int64, host productlog.HostLoad) productlog.LoadWindows {
	if l == nil {
		return nil
	}
	l.finish(end, host)
	out := make(productlog.LoadWindows, 0, l.count)
	for i := 0; i < l.count; i++ {
		w := l.windows[(l.next+len(l.windows)-l.count+i)%len(l.windows)]
		if w.End > end-30_000_000 && w.End <= end {
			out = append(out, w)
		}
	}
	return out
}

// Host queries run separately so a delayed disk counter cannot stall GC
// sampling or the termination observer. Only the latest reading is retained.
func (d *runtimeDiagnostics) sampleHost(ctx context.Context, latest *atomic.Pointer[productlog.HostLoad]) {
	read, closeHost := newHostSampler()
	defer closeHost()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		h := read()
		if h.CPUKnown && h.CPUPercent >= 95 {
			d.pressure.busy(time.Now())
		}
		h.AtMicros = d.stamp(time.Now())
		latest.Store(&h)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Label direct evidence first. A missed pulse alone cannot distinguish a
// remote stall from packet loss. Local delay is correlation, never proof.
func loadSignal(t gcFailureTrigger, windows productlog.LoadWindows) string {
	if t.canceled {
		return "canceled"
	}
	switch t.fault {
	case "fault_input_queue_timeout":
		return "input_backlog"
	case "fault_source_hook_failed", "fault_injection_not_applied", "fault_injection_partially_applied", "fault_injection_outcome_unknown":
		return "native_input"
	}
	switch t.network {
	case "network_reset", "network_unreachable", "network_aborted", "network_refused", "network_timeout", "network_failed", "network_access_denied":
		return "network_error"
	}
	for i := len(windows) - 1; i >= 0; i-- {
		w := windows[i]
		if t.notified-w.End >= productPeerTimeout.Microseconds() {
			break
		}
		if w.Tick >= productHeartbeatInterval.Microseconds() {
			if w.Host.CPUKnown && w.Host.CPUPercent >= 90 && w.Host.AtMicros >= w.Begin {
				return "cpu_busy_tick_late"
			}
			return "local_tick_late"
		}
	}
	return "unknown"
}
