package peer

import (
	"testing"
	"testing/synctest"
	"time"
)

type queueProbe struct {
	depth int
	wait  time.Duration
}

func (p *queueProbe) ObserveInputQueueDepth(n int)          { p.depth = max(n, p.depth) }
func (p *queueProbe) ObserveInputQueueWait(d time.Duration) { p.wait = d }

func TestInputQueueObserverCapturesSaturationAndResidence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newInputFrameQueue()
		probe := &queueProbe{}
		q.observer = probe
		for range q.entries {
			if !q.push(&queuedInputFrame{}) {
				t.Fatal("early saturation")
			}
		}
		if q.push(&queuedInputFrame{}) || probe.depth != len(q.entries) {
			t.Fatal("missing peak", probe)
		}
		time.Sleep(50 * time.Millisecond)
		if _, ok := q.pop(); !ok || probe.wait != 50*time.Millisecond {
			t.Fatal("lost queue time", probe)
		}
	})
}
