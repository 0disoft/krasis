package peerupdate

import (
	"strings"
	"testing"
	"time"
)

func TestInputObservationIsPeerScopedAndExpires(t *testing.T) {
	m := &Manager{}
	m.observePeer("ubuntu", PeerInfo{Protocol: 2, Generation: 579, Platform: "linux", UpdateChannel: "APT", InputState: InputWaitingPermission})
	now := time.Now()
	if state, platform := m.InspectInput("ubuntu", now); state != InputWaitingPermission || platform != "ubuntu" {
		t.Fatalf("fresh input = %q, %q", state, platform)
	}
	for _, check := range []struct {
		peer string
		at   time.Time
	}{{"other", now}, {"ubuntu", now.Add(7 * time.Second)}} {
		if state, platform := m.InspectInput(check.peer, check.at); state != "" || platform != "" {
			t.Fatalf("unconfirmed input = %q, %q", state, platform)
		}
	}
	m.observePeer("ubuntu", PeerInfo{Protocol: 2, Generation: 579, Platform: "linux", UpdateChannel: "APT"})
	if state, _ := m.InspectInput("ubuntu", time.Now()); state != "" {
		t.Fatalf("cleared portal request is still reported: %q", state)
	}
}

func TestPeerInspectionIsFreshScopedAndReadOnly(t *testing.T) {
	peer, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	now := time.Now()
	m := &Manager{peers: map[string]peerObservation{peer: {info: PeerInfo{Protocol: 2, Generation: 32, Revision: strings.Repeat("c", 40), Allowed: true}, at: now}}, status: Status{State: "READY", Peer: other}}
	for _, tc := range []struct {
		offset time.Duration
		state  string
	}{{0, "ONLINE"}, {15 * time.Second, "ONLINE"}, {16 * time.Second, "STALE"}, {-time.Second, "STALE"}} {
		v := m.InspectPeer(peer, now.Add(tc.offset))
		if v.State != tc.state {
			t.Fatalf("unexpected freshness: %+v", v)
		}
		if tc.state != "ONLINE" && (v.Generation != 0 || v.Revision != "" || v.Allowed) {
			t.Fatal("stale metadata exposed as current")
		}
	}
	if m.InspectPeer(other, now).State != "UNKNOWN" || m.status.State != "READY" || m.status.Peer != other {
		t.Fatal("inspection changed update state or crossed peers")
	}
}
