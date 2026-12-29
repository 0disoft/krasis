package wininput

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

type pressureSink struct{ *recordingSourceSink }

func (*pressureSink) MotionPressure() bool { return true }

func TestPressureMergesMotionAndWakesOnDiscreteBarrier(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sink := &pressureSink{&recordingSourceSink{sent: make(chan control.InputAction, 8)}}
		s := startSourceSession(t, 8, sink)
		move := control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}
		for _, edge := range []control.InputAction{
			{Kind: control.InputKeyDown, Code: 30}, {Kind: control.InputKeyUp, Code: 30},
			{Kind: control.InputButtonDown, Code: 1}, {Kind: control.InputButtonUp, Code: 1},
			{Kind: control.InputWheel, DeltaY: 120},
		} {
			start := time.Now()
			for range 10 {
				if !s.Offer(move) {
					t.Fatal("motion rejected")
				}
				synctest.Wait()
			}
			if len(sink.sent) != 0 {
				t.Fatal("early send")
			}
			if !s.Offer(edge) {
				t.Fatal("edge rejected")
			}
			synctest.Wait()
			if len(sink.sent) != 2 || (<-sink.sent).DeltaX != 10 || <-sink.sent != edge || time.Since(start) != 0 {
				t.Fatal("edge delayed, lost or reordered", edge)
			}
		}
		if !s.Offer(move) {
			t.Fatal("offer failed")
		}
		synctest.Wait()
		time.Sleep(4 * time.Millisecond)
		synctest.Wait()
		if len(sink.sent) != 1 || <-sink.sent != move {
			t.Fatal("isolated motion stalled")
		}
		if !s.Offer(move) {
			t.Fatal("offer failed")
		}
		synctest.Wait()
		s.Deactivate()
		time.Sleep(5 * time.Millisecond)
		synctest.Wait()
		if len(sink.sent) != 0 {
			t.Fatal("retired move replayed")
		}
	})
}

func TestPressureIgnoresWakeWithoutFollowingInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sink := &pressureSink{&recordingSourceSink{sent: make(chan control.InputAction, 2)}}
		s := startSourceSession(t, 8, sink)
		move := control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}
		if !s.Offer(move) {
			t.Fatal("motion rejected")
		}
		synctest.Wait()
		time.Sleep(3 * time.Millisecond)
		// The producer can observe motionWaiting after its own move was dequeued.
		select {
		case s.motionWake <- struct{}{}:
		default:
		}
		synctest.Wait()
		if len(sink.sent) != 0 {
			t.Fatal("wake without queued input flushed motion early")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if len(sink.sent) != 1 || <-sink.sent != move {
			t.Fatal("stale wake extended the original merge window")
		}
	})
}
