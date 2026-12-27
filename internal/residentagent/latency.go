package residentagent

import (
	"sync/atomic"

	"github.com/0disoft/krasis/internal/localapi"
)

// Inclusive upper bounds in microseconds. The last counter is overflow.
// No timestamps, coordinates, key identifiers or clipboard values are retained.
type latencyHistogram [8]atomic.Uint64

var latencyLimits = [...]int64{250, 1000, 4000, 8000, 15000, 30000, 100000}

// Nearest-rank bucket ceilings for p95 and p99. Zero means no observations.
// A value of -1 means above the last finite bucket, never an exact duration.
func percentileCaps(counts [8]uint64) (caps [2]int64) {
	var total uint64
	for _, n := range counts {
		total += n
	}
	if total == 0 {
		return
	}
	for i, tail := range [...]uint64{20, 100} {
		rank := total - total/tail
		caps[i] = -1
		for bucket, limit := range latencyLimits {
			if counts[bucket] >= rank {
				caps[i] = limit
				break
			}
			rank -= counts[bucket]
		}
	}
	return
}

func (h *latencyHistogram) record(us int64) {
	for i, limit := range latencyLimits {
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

// Read without draining the diagnostic sampler or retaining a session.
func (o *Operations) InputWait() localapi.InputWait {
	var counts [8]uint64
	var total uint64
	for i := range counts {
		counts[i] = o.inputWait[i].Load()
		total += counts[i]
	}
	caps := percentileCaps(counts)
	return localapi.InputWait{Count: total, P95: caps[0], P99: caps[1]}
}
