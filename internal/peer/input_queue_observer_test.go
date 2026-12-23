package peer

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/transport"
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

type inputDelayProbe struct {
	queueProbe
	delays []time.Duration
}

func (p *inputDelayProbe) ObserveQueuedInputDelay(wait time.Duration) {
	p.delays = append(p.delays, wait)
}

func TestQueueDelayIndicatorOnlyObservesInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newInputFrameQueue()
		probe := &inputDelayProbe{}
		q.observer = probe
		for _, kind := range []transport.MessageKind{transport.MessageControl, transport.MessageHeartbeat, transport.MessageInput} {
			var item queuedInputFrame
			item.frame.Kind = kind
			if !q.push(&item) {
				t.Fatal("push")
			}
		}
		time.Sleep(50 * time.Millisecond)
		for range 3 {
			if _, ok := q.pop(); !ok {
				t.Fatal("pop")
			}
		}
		if len(probe.delays) != 1 || probe.delays[0] != 50*time.Millisecond {
			t.Fatal(probe.delays)
		}
	})
}
