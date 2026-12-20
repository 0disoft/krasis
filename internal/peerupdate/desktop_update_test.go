package peerupdate

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"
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

func TestFreshPeerCannotRefreshExpiredDesktopReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sender := &Manager{generation: DesktopUpdateGeneration}
		receiver := &Manager{generation: DesktopUpdateGeneration}
		peer := strings.Repeat("b", 64)
		d := DesktopUpdate{App: DesktopUpdateGeneration, Installed: DesktopUpdateGeneration, Channel: "PREVIEW", Phase: "CURRENT"}
		observe := func(wantReport bool) {
			t.Helper()
			sender.observePeer(peer, PeerInfo{Protocol: 2, Generation: DesktopUpdateGeneration})
			receiver.observePeer(peer, sender.info(peer))
			now := time.Now()
			if got := receiver.InspectPeer(peer, now); got.State != "ONLINE" {
				t.Fatal(got)
			}
			_, remote := receiver.InspectDesktopUpdates(peer, now)
			if wantReport && (remote == nil || *remote != d) || !wantReport && remote != nil {
				t.Fatalf("desktop=%v want present=%v", remote, wantReport)
			}
		}
		sender.ReportDesktopUpdate(d, time.Now())
		observe(true)
		time.Sleep(16 * time.Second)
		observe(false)
		for range 12 {
			sender.ReportDesktopUpdate(d, time.Now())
			time.Sleep(5 * time.Second)
			observe(true)
		}
	})
}
