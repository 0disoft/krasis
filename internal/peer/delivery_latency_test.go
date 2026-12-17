package peer

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
)

// Process-local harness. Both endpoints use one monotonic clock. The sink
// acknowledges only simulated injection and never controls a desktop.
func TestFramedPointerDeliveryLatency(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	left, right := openFramedPipe(t)
	t.Cleanup(func() { left.Close(); right.Close() })
	input := &isolatedMoveConnection{next: make(chan struct{}, 1)}
	receiver, err := application.NewSessionRuntime(effectExecutor{}, input)
	if err != nil {
		t.Fatal(err)
	}
	source := newOutboundRuntime(t)
	if _, err = source.GrantOutbound(ctx, "session-1", "lease-1", "epoch-1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = receiver.GrantInbound(ctx, control.Event{Kind: control.EventInboundLeaseGranted, SessionID: "session-1", LeaseID: "lease-1"}, "epoch-1", time.Now()); err != nil {
		t.Fatal(err)
	}
	sink, err := NewOutboundActionSink(testWriteCoordinator(t, left), source, left)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := runSession(ctx, right, nil, receiver, nil, nil, time.Now, 10*time.Second, nil); ctx.Err() == nil {
			t.Errorf("early receiver exit: %v", err)
		}
	}()
	defer func() { cancel(); left.Close(); right.Close(); <-done }()
	const count = 10000
	samples := make([]time.Duration, count)
	for i := range samples {
		start := time.Now()
		if err := sink.SendAction(ctx, control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}, func() bool { return true }); err != nil {
			t.Fatal(err)
		}
		select {
		case <-input.next:
			samples[i] = time.Since(start)
		case <-done:
			t.Fatal("receiver stopped")
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	slices.Sort(samples)
	t.Logf("source through framed pipe to simulated injection n=%d p50=%s p95=%s p99=%s", count, samples[4999], samples[9499], samples[9899])
}
