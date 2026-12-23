package peer

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

func TestHeartbeatPassesOnlyOneQueuedMotion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		r := newOutboundRuntime(t)
		if _, err := r.GrantOutbound(ctx, "session-1", "lease-1", "epoch-1", time.Now()); err != nil {
			t.Fatal(err)
		}
		writer := &recordingFrameWriter{}
		c := testWriteCoordinator(t, writer)
		if err := c.acquire(ctx, orderedWrite); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 6)
		send := func(action control.InputAction) {
			go func() { done <- SendInputAction(ctx, c, r, action) }()
			synctest.Wait()
		}
		pulse := func() {
			go func() { _, err := PulseLiveness(ctx, c, r, time.Now, 2*time.Second); done <- err }()
			synctest.Wait()
		}
		send(control.InputAction{Kind: control.InputKeyDown, Code: 30})
		send(control.InputAction{Kind: control.InputKeyUp, Code: 30})
		pulse()
		send(control.InputAction{Kind: control.InputPointerMove, DeltaX: 4})
		pulse()
		pulse()
		if len(writer.frames) != 0 {
			t.Fatal("active writer bypassed")
		}
		c.release()
		for range 6 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		var order []string
		var seq uint64
		for _, f := range writer.frames {
			if f.Kind == transport.MessageHeartbeat {
				order = append(order, "pulse")
				continue
			}
			env, action, err := transport.DecodeInputPayload(f.Payload)
			seq++
			if err != nil || env.Sequence != seq {
				t.Fatal(env, err)
			}
			order = append(order, string(action.Kind))
		}
		if !slices.Equal(order, []string{string(control.InputKeyDown), string(control.InputKeyUp), "pulse", "pulse", string(control.InputPointerMove), "pulse"}) {
			t.Fatal(order)
		}
	})
}

func TestQueuedRevokeStillFencesPulse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		r, _ := newInboundRuntime(t)
		writer := &recordingFrameWriter{}
		c := testWriteCoordinator(t, writer)
		returns, err := NewReturnController(c, r, &recordingReturnBoundary{})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.acquire(ctx, orderedWrite); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 2)
		go func() { done <- returns.Revoke(ctx, control.ReturnIntent{SessionID: "session-1", Epoch: "epoch-1"}) }()
		synctest.Wait()
		go func() { _, err := PulseLiveness(ctx, c, r, fixedClock(time.Unix(101, 0)), 3*time.Second); done <- err }()
		synctest.Wait()
		c.release()
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if len(writer.frames) != 1 || writer.frames[0].Kind != transport.MessageControl {
			t.Fatal("pulse crossed revoke", writer.frames)
		}
	})
}

func TestCanceledPriorityHandoffNeverStrandsWriter(t *testing.T) {
	for _, handoff := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			c := testWriteCoordinator(t, &recordingFrameWriter{})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if err := c.acquire(ctx, orderedWrite); err != nil {
				t.Fatal(err)
			}
			motion := make(chan error, 1)
			go func() { motion <- c.execute(context.Background(), motionWrite, func(FrameWriter) error { return nil }) }()
			synctest.Wait()
			pulse := make(chan error, 1)
			go func() {
				pulse <- c.execute(ctx, heartbeatWrite, func(FrameWriter) error { return errors.New("executed canceled pulse") })
			}()
			synctest.Wait()
			cancel()
			if !handoff {
				synctest.Wait()
			}
			c.release()
			if err := <-pulse; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if err := <-motion; err != nil {
				t.Fatal(err)
			}
			if err := c.Execute(context.Background(), func(FrameWriter) error { return nil }); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestUncontendedWriteAdmissionDoesNotAllocate(t *testing.T) {
	c := testWriteCoordinator(t, &recordingFrameWriter{})
	op := func(FrameWriter) error { return nil }
	if n := testing.AllocsPerRun(100, func() {
		if err := c.execute(context.Background(), motionWrite, op); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Fatal("uncontended motion admission allocations", n)
	}
}
