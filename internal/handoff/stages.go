package handoff

import (
	"context"
	"slices"
	"time"
)

// Each stage uses one process clock. Different rows may overlap or have
// different populations and must never be summed to estimate wire latency.
type Distribution struct {
	Count int    `json:"count"`
	Mean  uint32 `json:"meanMicros"`
	P95   uint32 `json:"p95Micros"`
	Max   uint32 `json:"maxMicros"`
}

type StageReport struct {
	Boundary Distribution `json:"boundary"`
	Exchange Distribution `json:"exchange"`
	Capture  Distribution `json:"capture"`
	Entry    Distribution `json:"entry"`
	First    Distribution `json:"first"`
	Dispatch Distribution `json:"dispatch"`
	Applied  uint64       `json:"applied"`
}

type stageWindow struct {
	values      [128]uint32
	count, next int
}

func (w *stageWindow) add(us int64) {
	if us < 0 || us > Window.Microseconds() {
		return
	}
	w.values[w.next] = uint32(us)
	w.next = (w.next + 1) % len(w.values)
	w.count = min(w.count+1, len(w.values))
}

func (w stageWindow) distribution() Distribution {
	if w.count == 0 {
		return Distribution{}
	}
	values := w.values[:w.count]
	slices.Sort(values)
	var sum uint64
	for _, v := range values {
		sum += uint64(v)
	}
	return Distribution{w.count, uint32((sum + uint64(w.count/2)) / uint64(w.count)), values[(95*w.count+99)/100-1], values[w.count-1]}
}

// Only the runtime can distinguish actual injection from successfully draining
// a retired envelope. The first sample is owned by its synchronous dispatch.
func Applied(ctx context.Context) {
	if v, ok := ctx.Value(sampleKey{}).(*sample); ok && v.first {
		v.applied = true
	}
}

func (w *TimingWindow) Stages() StageReport {
	w.mu.Lock()
	boundary, exchange, capture, entry, first, dispatch := w.boundary, w.exchange, w.capture, w.entry, w.first, w.dispatch
	w.mu.Unlock()
	return StageReport{Boundary: boundary.distribution(), Exchange: exchange.distribution(), Capture: capture.distribution(), Entry: entry.distribution(), First: first.distribution(), Dispatch: dispatch.distribution()}
}

func (w *stageWindow) record(v Vector, stage Stage) {
	if v.Measured&(1<<stage) != 0 {
		w.add(v.Micros[stage])
	}
}

func (s *Summary) measureTransition(duration time.Duration) {
	if duration >= 0 && duration <= Window {
		s.transition = duration.Microseconds()
		s.transitionMeasured = true
	}
}
