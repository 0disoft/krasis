package residentagent

import (
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/truststore"
)

func TestClipboardRetryIsBoundToTrustedSelectedPeerAndRequiredPermission(t *testing.T) {
	peer, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	store := &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{
		{Fingerprint: peer, Alias: "first"}, {Fingerprint: other, Alias: "second"},
	}}}
	o := testOperationsWithTrust(t, store)
	root := t.TempDir()
	if _, err := peercredentials.ProtectSecurityDirectory(root); err != nil {
		t.Fatal(err)
	}
	manager, err := peerupdate.Open(root, localapi.AgentGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	o.updates = manager
	if err := manager.SetClipboardPeer(peer); err != nil {
		t.Fatal(err)
	}
	original := manager.ClipboardAccessTarget()
	manager.SetClipboardAccess(original, peerupdate.ClipboardPermissionExpired)
	if got := o.DesktopClipboard(t.Context(), ""); got.Access != peerupdate.ClipboardPermissionExpired || got.PeerAccess != "" {
		t.Fatalf("expiry or unknown peer state lost: %+v", got)
	}
	if got := o.DesktopClipboard(t.Context(), other); got.Code != "rejected" {
		t.Fatalf("retried permission for a different peer: %+v", got)
	}
	revoked := time.Now()
	store.document.Peers[0].RevokedAt = &revoked
	if got := o.DesktopClipboard(t.Context(), peer); got.Code != "rejected" {
		t.Fatalf("retried permission for a revoked peer: %+v", got)
	}
	store.document.Peers[0].RevokedAt = nil
	if got := o.DesktopClipboard(t.Context(), peer); got.Code != "ok" || got.Peer != peer ||
		got.Access != peerupdate.ClipboardRecovering {
		t.Fatalf("retry should keep the peer and start recovery: %+v", got)
	}
	manager.SetClipboardAccess(original, peerupdate.ClipboardReady)
	if got := o.DesktopClipboard(t.Context(), ""); got.Access != peerupdate.ClipboardRecovering {
		t.Fatalf("an old worker marked the replacement ready: %+v", got)
	}
	if got := o.DesktopClipboard(t.Context(), peer); got.Code != "rejected" {
		t.Fatalf("queued a second retry during recovery: %+v", got)
	}
	if err := manager.SetClipboardPeer(other); err != nil {
		t.Fatal(err)
	}
	if got := o.DesktopClipboard(t.Context(), ""); got.Peer != other || got.Access != "" {
		t.Fatalf("previous readiness leaked to a new selection: %+v", got)
	}
}
