package netobserve

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestNativePathBurstCoalescesAndPollingSurvives(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var notify func()
		var samples atomic.Int32
		stopped := false
		m := startWatching(t.Context(), func(ctx context.Context, send func()) {
			notify = send
			<-ctx.Done()
			stopped = true
		}, func(context.Context) Snapshot { samples.Add(1); return Snapshot{Link: LinkUsable, topologyKnown: true} }, nil)
		defer m.Close()
		synctest.Wait()
		start := time.Now()
		for range 50 {
			notify()
		}
		if err := m.Wait(t.Context(), 30*time.Second); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if time.Since(start) != 150*time.Millisecond || samples.Load() != 2 || m.PathRevision() != 1 || len(m.PathChanges()) != 1 {
			t.Fatal(time.Since(start), samples.Load(), m.PathRevision(), len(m.PathChanges()))
		}
		time.Sleep(interval)
		synctest.Wait()
		if samples.Load() != 3 || len(m.restored) != 0 {
			t.Fatal("polling lost or duplicate retry", samples.Load())
		}
		m.Close()
		if !stopped {
			t.Fatal("notification owner leaked")
		}
	})
}

func TestNativePathWaitsForUsableNetwork(t *testing.T) {
	m := newMonitor(t.Context(), nil)
	defer m.cancel()
	m.observePath(Snapshot{Link: LinkDown}, time.Now(), true)
	if len(m.restored) != 0 || len(m.PathChanges()) != 1 {
		t.Fatal("down link should notify listener only")
	}
	m.observe(Snapshot{Link: LinkUsable}, time.Now())
	if len(m.restored) != 1 {
		t.Fatal("usable link failed to wake")
	}
}

func TestNativePathWatcherStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); watchPath(ctx, func() {}) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("native watcher blocked shutdown")
	}
}
