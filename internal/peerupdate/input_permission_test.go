package peerupdate

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestInputPermissionObservationExpiresWithoutRefreshingItsStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &Manager{}
		const peer = "peer"
		waiting := PeerInfo{Platform: "linux", Generation: 608, InputState: InputWaitingPermission}
		m.observePeer(peer, waiting)
		first := time.Now()
		time.Sleep(2 * time.Second)
		m.observePeer(peer, waiting)
		if got := m.InspectWorkspace(peer, time.Now()); got.InputWaitingSince != first || got.LastSeen == first {
			t.Fatal(got)
		}
		expired := waiting
		expired.InputState = InputPermissionExpired
		m.observePeer(peer, expired)
		if got := m.InspectWorkspace(peer, time.Now()); got.State != InputPermissionExpired || got.InputWaitingSince != first {
			t.Fatal(got)
		}
		time.Sleep(7 * time.Second)
		if got := m.InspectWorkspace(peer, time.Now()); got.State != "" || !got.InputWaitingSince.IsZero() {
			t.Fatal("stale permission observation still exposed", got)
		}
		expired.Generation++
		m.observePeer(peer, expired)
		if got := m.InspectWorkspace(peer, time.Now()); !got.InputWaitingSince.IsZero() {
			t.Fatal("a replacement agent inherited the old prompt", got)
		}
		waiting.Generation = expired.Generation
		requested := time.Now()
		time.Sleep(time.Second)
		m.observePeerExchange(peer, waiting, requested, false)
		if got := m.InspectWorkspace(peer, time.Now()); got.InputWaitingSince != requested {
			t.Fatal("a delayed response must use the beginning of its request", got)
		}
		m.observePeerExchange(peer, expired, requested.Add(-time.Second), false)
		if got := m.InspectWorkspace(peer, time.Now()); !got.InputWaitingSince.IsZero() {
			t.Fatal("expiry from an older exchange was attributed to the new prompt", got)
		}
	})
}
