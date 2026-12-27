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

func TestWorkspaceRuntimeHints(t *testing.T) {
	m := &Manager{generation: 654}
	peer := strings.Repeat("c", 64)
	for _, value := range []string{`{}`, `{"workspaceV1":null}`, `{"workspaceV1":{"ring":"TEST","mode":"bad"}}`, `{"workspaceV1":{"mode":"IDLE","ring":"unknown"}}`} {
		var cap PeerCapabilities
		if e := json.Unmarshal([]byte(value), &cap); e != nil || cap.Workspace.Valid() {
			t.Fatal(value, e)
		}
	}
	m.WorkspaceRuntime = func() WorkspaceRuntime { return WorkspaceRuntime{Mode: "LEGACY", Ring: "TEST"} }
	raw, e := json.Marshal(m.info(peer))
	if e != nil {
		t.Fatal(e)
	}
	info, e := readPeerInfo(bytes.NewReader(raw))
	if e != nil {
		t.Fatal(e)
	}
	m.observePeer(peer, info)
	now := time.Now()
	if got, platform := m.InspectWorkspaceRuntime(peer, now); got != m.WorkspaceRuntime() || platform == "" {
		t.Fatal(got, platform)
	}
	if got, _ := m.InspectWorkspaceRuntime(peer, now.Add(7*time.Second)); got.Valid() {
		t.Fatal("expired")
	}
	info.Features.Workspace = WorkspaceRuntime{}
	m.observePeer(peer, info)
	if got, _ := m.InspectWorkspaceRuntime(peer, time.Now()); got.Valid() {
		t.Fatal("legacy response retained preview state")
	}
}

func TestUpdateEvidenceBoundToRecipientAndObservation(t *testing.T) {
	m := &Manager{generation: 686}
	peer, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	d := DesktopUpdate{App: 686, Installed: 686, Candidate: 686, Channel: "APT", Phase: "CURRENT"}
	now := time.Now()
	m.ReportDesktopRecovery(d, peer, now)
	m.observePeer(peer, PeerInfo{Protocol: 2, Generation: 685})
	if m.info(peer).UpdateReconnected {
		t.Fatal("legacy peer")
	}
	for _, p := range []string{peer, other} {
		m.observePeer(p, PeerInfo{Protocol: 2, Generation: 686})
	}
	if m.info(other).UpdateReconnected {
		t.Fatal("wrong peer")
	}
	body, err := json.Marshal(m.info(peer))
	if err != nil || bytes.Contains(body, []byte(peer)) {
		t.Fatal(err, string(body))
	}
	wire, err := readPeerInfo(bytes.NewReader(body))
	if err != nil || !wire.UpdateReconnected {
		t.Fatal(err, wire)
	}
	m.observePeer(peer, wire)
	_, _, _, e := m.InspectUpdateProgress(peer, time.Now())
	if !e.LocalReconnected || !e.PeerReconnected || e.LocalAt != now.UnixMilli() || e.PeerAt < e.LocalAt {
		t.Fatal(e)
	}
	_, _, _, e = m.InspectUpdateProgress(peer, time.Now().Add(7*time.Second))
	if e.PeerAt != 0 || e.PeerReconnected || !e.LocalReconnected {
		t.Fatal(e)
	}
	m.ReportDesktopUpdate(d, time.Now())
	if m.info(peer).UpdateReconnected {
		t.Fatal("ordinary refresh retained proof")
	}
}
