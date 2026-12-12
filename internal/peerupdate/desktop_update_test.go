package peerupdate

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDesktopProgressVersionGatesAndExpiry(t *testing.T) {
	m := &Manager{generation: 623}
	now := time.Now()
	peer := strings.Repeat("a", 64)
	d := DesktopUpdate{App: 623, Installed: 624, Candidate: 624, Channel: "APT", Phase: "WAITING_SAFE_RESTART"}
	m.ReportDesktopUpdate(d, now)
	m.observePeer(peer, PeerInfo{Protocol: 2, Generation: 622})
	if m.info(peer).Desktop != nil {
		t.Fatal("legacy peer received new fields")
	}
	m.observePeer(peer, PeerInfo{Protocol: 2, Generation: 623})
	body, err := json.Marshal(m.info(peer))
	if err != nil {
		t.Fatal(err)
	}
	wire, err := readPeerInfo(bytes.NewReader(body))
	if err != nil || wire.Desktop == nil || *wire.Desktop != d {
		t.Fatal(wire.Desktop, err)
	}
	m.observePeer(peer, wire)
	local, remote := m.InspectDesktopUpdates(peer, time.Now())
	if local == nil || remote == nil || *remote != d || *local != d {
		t.Fatal(local, remote)
	}
	if _, stale := m.InspectDesktopUpdates(peer, time.Now().Add(7*time.Second)); stale != nil {
		t.Fatal("stale progress")
	}
	if stale, _ := m.InspectDesktopUpdates(peer, time.Now().Add(16*time.Second)); stale != nil {
		t.Fatal("stale local report")
	}
	if _, other := m.InspectDesktopUpdates(strings.Repeat("b", 64), time.Now()); other != nil {
		t.Fatal("wrong peer")
	}
}
