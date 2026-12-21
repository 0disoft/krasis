package residentagent

import "time"

// HandoffMark is local, ephemeral and payload-free. Do not compare clocks
// on different hosts. Delivery is input-port completion, not an app receipt.
type HandoffMark struct {
	Phase HandoffPhase
	At    time.Time
}
type HandoffPhase uint8

const (
	BoundaryObserved HandoffPhase = iota + 1
	LeaseCommitted
	InputDelivered
)

// The observer owns the channel until the run ends. A slow observer drops
// marks rather than delaying a release. Discard incomplete measurements.
func (h *HandoffRun) mark(phase HandoffPhase, at time.Time) {
	if h == nil || h.Timing == nil {
		return
	}
	if at.IsZero() {
		if phase == BoundaryObserved {
			return
		}
		at = time.Now()
	}
	select {
	case h.Timing <- HandoffMark{phase, at}:
	default:
	}
}
