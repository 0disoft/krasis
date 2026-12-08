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
	if _, _, transfer := m.DesktopClipboardStatus(time.Now()); transfer.State != "" {
		t.Fatalf("lost portal selection still reported ready: %+v", transfer)
	}
}
