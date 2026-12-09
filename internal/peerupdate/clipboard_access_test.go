package peerupdate

import (
	"strings"
	"testing"
	"time"
)

func TestClipboardAccessIsScopedToTheSelectedPeerAndClearsLostPasteReadiness(t *testing.T) {
	peer, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	m := &Manager{}
	m.clipboard.peer = peer
	target := m.ClipboardAccessTarget()
	m.SetClipboardAccess(target, ClipboardReady)
	if info := m.info(peer); info.Features.ClipboardAccess != ClipboardReady || info.Clipboard {
		t.Fatalf("native readiness should be independent of transfer liveness: %+v", info)
	}
	if info := m.info(other); info.Features.ClipboardAccess != "" {
		t.Fatalf("clipboard access leaked to an unselected peer: %+v", info)
	}
	m.clipboard.transfer = ClipboardTransfer{State: "APPLIED", Format: "png", Direction: "RECEIVE"}
	m.SetClipboardAccess(target, ClipboardRecovering)
	m.SetClipboardAccess(target, ClipboardReady)
	if _, _, transfer, _ := m.DesktopClipboardStatus(time.Now()); transfer.State != "" {
		t.Fatalf("lost portal selection still reported ready: %+v", transfer)
	}
}

func TestClipboardObservationTracksOneTransferAndExpiresAfterLocalCopy(t *testing.T) {
	peer, id := strings.Repeat("a", 64), strings.Repeat("1", 32)
	m := &Manager{}
	m.clipboard.peer = peer
	m.clipboard.setTransferLocked(id, ClipboardTransfer{State: "RECEIVING", Format: "png", Direction: "RECEIVE"})
	m.clipboard.transferAt = time.Now().Add(-2 * time.Second)
	m.clipboard.transferStep = m.clipboard.transferAt
	step := m.clipboard.transferStep
	m.clipboardProgress(peer, id, "RECEIVE", "png", 32, 64)
	if !m.clipboard.transferStep.Equal(step) {
		t.Fatal("progress reset the phase clock")
	}
	m.clipboard.setTransferLocked(id, ClipboardTransfer{State: "READY", Format: "png", Direction: "RECEIVE", Bytes: 64, Total: 64})
	m.clipboard.in = &ClipboardValue{ID: id}
	if _, err := m.clipboardIncomingSnapshot(peer, id, false); err != nil {
		t.Fatal(err)
	}
	_, _, transfer, observed := m.DesktopClipboardStatus(m.clipboard.transferStep.Add(5 * time.Second))
	if transfer.State != "APPLIED" || observed == nil || observed.ElapsedMillis < 2000 || observed.StateAgeMillis != 5000 {
		t.Fatalf("transfer %+v, observation %+v", transfer, observed)
	}
	if _, err := m.clipboardIncomingSnapshot(peer, "", true); err != nil {
		t.Fatal(err)
	}
	if _, _, transfer, observed := m.DesktopClipboardStatus(time.Now()); transfer.State != "" || observed != nil {
		t.Fatalf("superseded image still reported paste readiness: %+v, %+v", transfer, observed)
	}
}
