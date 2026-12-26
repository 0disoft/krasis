//go:build linux || windows

package residentagent

import (
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
)

// Keep one in-memory measurement scope. A new route revision never inherits
// timing data, button state, or positions from an older revision.
type positionStats struct {
	paused                       atomic.Bool
	droppedUntil                 atomic.Int64
	group                        string
	revision                     uint64
	observed, eligible, replaced atomic.Uint64
	baseline, current            atomic.Int64
	fallback                     atomic.Bool
}

func (o *Operations) positionPolicy(group string, revision uint64, rect control.MonitorRect, enabled bool) *peer.PositionPolicy {
	stats := o.positions.Load()
	if stats == nil || stats.group != group || stats.revision != revision {
		stats = &positionStats{group: group, revision: revision}
		o.positions.Store(stats)
	}
	if enabled {
		if stats.fallback.Swap(false) {
			stats.current.Store(0)
			stats.replaced.Store(0)
		}
	}
	// Only the dispatcher updates the window. The second largest of 100
	// samples is nearest-rank p99. Never sort or allocate under the FIFO lock.
	var largest, second time.Duration
	var count, bad int
	return &peer.PositionPolicy{Rect: rect, Enabled: enabled, Replaced: func() {
		if enabled {
			stats.replaced.Add(1)
		} else {
			stats.eligible.Add(1)
		}
	}, ObserveWait: func(wait time.Duration) bool {
		if !enabled {
			stats.observed.Add(1)
		}
		if wait >= largest {
			second, largest = largest, wait
		} else if wait > second {
			second = wait
		}
		count++
		if count < 100 {
			return false
		}
		p99 := second
		count, largest, second = 0, 0, 0
		if !enabled {
			stats.baseline.Store(int64(p99))
			return false
		}
		stats.current.Store(int64(p99))
		baseline := time.Duration(stats.baseline.Load())
		if baseline > 0 && p99 > max(baseline*2, baseline+10*time.Millisecond) {
			bad++
		} else {
			bad = 0
		}
		if bad < 2 {
			return false
		}
		stats.fallback.Store(true)
		return true
	}}
}

func (o *Operations) pauseEligible(group string, revision uint64) bool {
	st := o.positions.Load()
	if st == nil || st.group != group || st.revision != revision || st.fallback.Load() || st.replaced.Load() == 0 {
		return false
	}
	p99 := time.Duration(st.current.Load())
	return p99 > 0 && p99 < 50*time.Millisecond
}
