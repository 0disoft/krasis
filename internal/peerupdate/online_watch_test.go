package peerupdate

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestOnlineWakeScopedToWaitingPeer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &Manager{}
		peer := strings.Repeat("a", 64)
		wake, remove := m.WatchOnline(peer)
		defer remove()
		// An appearance before backoff must not accumulate retry credits.
		m.observePeer(peer, PeerInfo{})
		done := make(chan struct{})
		go func() { <-wake; close(done) }()
		synctest.Wait()
		m.observePeer(strings.Repeat("b", 64), PeerInfo{})
		m.observePeer(peer, PeerInfo{})
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("unrelated peer or periodic refresh woke retry")
		default:
		}
		time.Sleep(7 * time.Second)
		m.observePeer(peer, PeerInfo{})
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("returning peer did not wake pending wait")
		}
		remove()
		if len(m.onlineWatchers) != 0 {
			t.Fatal("subscription leaked")
		}
	})
}
