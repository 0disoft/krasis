package peerupdate

import (
	"strings"
	"testing"
	"time"
)

func TestFeatureRefreshPreservesOneTimeConsent(t *testing.T) {
	m := openFileAgentGeneration(t, t.TempDir(), 662)
	peer := strings.Repeat("b", 64)
	if ok, err := m.EnableSessionText(peer); err != nil || !ok {
		t.Fatal(ok, err)
	}
	selection := m.ClipboardAccessTarget()
	m.SetClipboardAccess(selection, ClipboardPermissionRequired)
	_, wake := m.ClipboardChanges()
	m.RefreshFeatures("other")
	select {
	case <-wake:
		t.Fatal("unrelated peer woke clipboard")
	default:
	}
	m.RefreshFeatures(peer)
	select {
	case <-wake:
	default:
		t.Fatal("selected clipboard not refreshed")
	}
	if m.ClipboardAccessTarget() != selection || m.clipboard.scope != "session" || m.clipboard.imageAllowed || m.clipboard.filesAllowed || m.clipboard.access != ClipboardPermissionRequired {
		t.Fatal("consent changed")
	}
	if len(m.files.queueWake) == 0 {
		t.Fatal("queue not notified")
	}
}

func TestFeatureEvidenceFencedByAcquisition(t *testing.T) {
	now := time.Now()
	since := now.Add(-time.Second)
	const peer = "peer"
	m := &Manager{peers: peerDirectory{}}
	m.clipboard.peer = peer
	m.clipboard.access = ClipboardReady
	m.clipboard.activeUntil = since.Add(-time.Millisecond).Add(clipboardActivityTTL)
	info := PeerInfo{Platform: "linux", InputState: InputSendReceive, Clipboard: true, Features: PeerCapabilities{ClipboardAccess: ClipboardReady}}
	m.peers.record(peer, info, since.Add(-time.Millisecond), false, now)
	job := &fileJob{FileTransferJob: FileTransferJob{State: fileSending, Peer: peer}, resumable: true, lastControl: since.Add(-time.Millisecond), deadline: now.Add(time.Minute), offset: 123}
	m.files.out = job
	if v := m.InspectFeatures(peer, since, now); v.PeerInput != "" || v.Remote != "" || v.Local != ClipboardRecovering || v.FileLink != fileWaitingLink {
		t.Fatal(v)
	}
	m.peers.record(peer, info, now, false, now)
	m.clipboard.activeUntil = now.Add(clipboardActivityTTL)
	job.lastControl, job.resuming = now, true
	if v := m.InspectFeatures(peer, since, now); v.PeerInput != InputSendReceive || v.Remote != ClipboardReady || v.Local != ClipboardReady || v.FileLink != fileResuming || job.offset != 123 {
		t.Fatal(v)
	}
	if v := m.InspectFeatures("other", since, now); v != (FeatureReadiness{}) {
		t.Fatal("cross-peer status", v)
	}
	if v := m.InspectFeatures(peer, since, job.deadline); v.FileLink != "EXPIRED" || v.PeerInput != "" || v.Remote != "" {
		t.Fatal(v)
	}
}
