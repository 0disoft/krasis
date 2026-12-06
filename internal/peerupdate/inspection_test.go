package peerupdate

import (
	"bytes"
	"encoding/json"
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

func TestPermissionExpiryIsAnOptionalAuthenticatedInputState(t *testing.T) {
	m := &Manager{}
	const paired = "paired"
	info := PeerInfo{Protocol: 2, Generation: 590, Platform: "linux", UpdateChannel: "APT", InputState: InputPermissionExpired}
	image, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := readPeerInfo(bytes.NewReader(image))
	if err != nil {
		t.Fatal(err)
	}
	m.observePeer(paired, decoded)
	now := time.Now()
	if state, platform := m.InspectInput(paired, now); state != InputPermissionExpired || platform != "ubuntu" {
		t.Fatalf("fresh Ubuntu notice = %q, %q", state, platform)
	}
	if state, _ := m.InspectInput(paired, now.Add(7*time.Second)); state != "" {
		t.Fatalf("stale timeout = %q", state)
	}
	if state, _ := m.InspectInput("unrelated", now); state != "" {
		t.Fatalf("timeout for unrelated peer = %q", state)
	}
	info.Platform, info.UpdateChannel = "windows", ""
	m.observePeer(paired, info)
	if state, _ := m.InspectInput(paired, time.Now()); state != "" {
		t.Fatalf("timeout asserted by Windows = %q", state)
	}
	info.Platform, info.InputState = "linux", ""
	m.observePeer(paired, info)
	if state, _ := m.InspectInput(paired, time.Now()); state != "" {
		t.Fatalf("peer without a refreshed timeout = %q", state)
	}
}
