package residentagent

import "sync/atomic"

// Inclusive upper bounds in microseconds. The last counter is overflow.
// No timestamps, coordinates, key identifiers or clipboard values are retained.
type latencyHistogram [8]atomic.Uint64

func (h *latencyHistogram) record(us int64) {
	for i, limit := range [...]int64{250, 1000, 4000, 8000, 15000, 30000, 100000} {
		if us <= limit {
			h[i].Add(1)
			return
		}
	}
	h[len(h)-1].Add(1)
}

func (h *latencyHistogram) drain() (v [8]uint64) {
	for i := range h {
		v[i] = h[i].Swap(0)
	}
	return v
}
