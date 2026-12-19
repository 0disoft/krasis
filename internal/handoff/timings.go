package handoff

import (
	"slices"
	"sync"
)

// TimingWindow includes only completed handoffs. Each measurement uses
// a single local clock. It holds no peer, key, coordinate or wall-clock data.
type TimingWindow struct {
	mu                                                  sync.Mutex
	boundary, exchange, capture, entry, first, dispatch stageWindow
}

type TimingReport struct {
	Count int    `json:"count"`
	P50   uint32 `json:"p50Micros"`
	P95   uint32 `json:"p95Micros"`
	P99   uint32 `json:"p99Micros"`
}

func (w *TimingWindow) Observe(s Summary) {
	if s.Incomplete || s.End != "ok" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	switch s.Role {
	case "source":
		if s.Exchange != nil && s.Exchange.Valid(s.Role) && s.Exchange.Measured&(1<<RequestWrittenToGrantRead) != 0 {
			w.exchange.add(int64(s.Exchange.Micros[RequestWrittenToGrantRead]))
		}
		if s.transitionMeasured {
			w.boundary.add(s.transition)
		}
		w.capture.record(s.Preparation, CaptureActivate)
	case "receiver":
		w.entry.record(s.Preparation, EntryPrepare)
		if s.transitionMeasured && s.First.Outcome == "ok" {
			w.first.add(s.transition)
			w.dispatch.record(s.First, Dispatch)
		}
	}
}

func (w *TimingWindow) Report() TimingReport {
	w.mu.Lock()
	a, n := w.exchange.values, w.exchange.count
	w.mu.Unlock()
	if n == 0 {
		return TimingReport{}
	}
	slices.Sort(a[:n])
	rank := func(percent int) uint32 { return a[(n*percent+99)/100-1] }
	return TimingReport{n, rank(50), rank(95), rank(99)}
}
