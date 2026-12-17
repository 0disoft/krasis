package handoff

import (
	"slices"
	"sync"
)

// TimingWindow includes only completed request-to-grant exchanges measured
// by one source clock. It holds no peer, key, coordinate or wall-clock data.
type TimingWindow struct {
	mu          sync.Mutex
	samples     [128]uint32
	next, count int
}

type TimingReport struct {
	Count int    `json:"count"`
	P50   uint32 `json:"p50Micros"`
	P95   uint32 `json:"p95Micros"`
	P99   uint32 `json:"p99Micros"`
}

func (w *TimingWindow) Observe(s Summary) {
	if s.Role != "source" || s.Incomplete || s.End != "ok" || s.Exchange == nil || !s.Exchange.Valid(s.Role) || s.Exchange.Measured&(1<<RequestWrittenToGrantRead) == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.samples[w.next] = s.Exchange.Micros[RequestWrittenToGrantRead]
	w.next = (w.next + 1) % len(w.samples)
	w.count = min(w.count+1, len(w.samples))
}

func (w *TimingWindow) Report() TimingReport {
	w.mu.Lock()
	a, n := w.samples, w.count
	w.mu.Unlock()
	if n == 0 {
		return TimingReport{}
	}
	slices.Sort(a[:n])
	rank := func(percent int) uint32 { return a[(n*percent+99)/100-1] }
	return TimingReport{n, rank(50), rank(95), rank(99)}
}
