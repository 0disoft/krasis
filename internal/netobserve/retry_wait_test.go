package netobserve

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestRetryWaitForPeerWakeAndStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newMonitor(t.Context(), nil)
		defer m.cancel()
		online := make(chan struct{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		start := time.Now()
		go func() { done <- m.WaitForPeer(ctx, 30*time.Second, online) }()
		synctest.Wait()
		online <- struct{}{}
		if err := <-done; err != nil || time.Since(start) != 0 {
			t.Fatalf("wake was not immediate: %v", err)
		}
		close(online)
		if err := m.WaitForPeer(ctx, time.Second, online); err != nil || time.Since(start) != time.Second {
			t.Fatalf("closed watcher woke retry: %v", err)
		}
		cancel()
		if err := m.WaitForPeer(ctx, time.Second, online); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}

func TestRetryLinkDownRequiresCurrentEvidence(t *testing.T) {
	m := newMonitor(t.Context(), nil)
	defer m.cancel()
	for _, link := range []Link{LinkDown, LinkUnknown, LinkDown, LinkUsable} {
		m.observe(Snapshot{Link: link}, time.Now())
		if m.LinkDown() != (link == LinkDown) {
			t.Fatalf("stale retry evidence for %v", link)
		}
	}
}

func TestPathRevisionTracksChangesWithoutConsumingWake(t *testing.T) {
	m := newMonitor(t.Context(), nil)
	defer m.cancel()
	s := Snapshot{Link: LinkUsable, topologyKnown: true}
	m.observe(s, time.Now())
	m.RetryNow()
	m.observe(s, time.Now())
	if m.PathRevision() != 0 {
		t.Fatal("unchanged path invalidated cooldown")
	}
	s.topology[0]++
	m.observe(s, time.Now())
	m.observe(s, time.Now())
	if m.PathRevision() != 1 || len(m.restored) != 1 {
		t.Fatal("path change must preserve wake")
	}
	s.Link = LinkDown
	m.observe(s, time.Now())
	s.Link = LinkUsable
	m.observe(s, time.Now())
	if m.PathRevision() != 2 {
		t.Fatal("restoration did not invalidate cooldown")
	}
}
