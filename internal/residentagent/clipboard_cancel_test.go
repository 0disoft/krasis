package residentagent

import (
	"context"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/truststore"
)

type clipboardCancellingTrust struct {
	stubTrustStore
	cancel context.CancelFunc
}

func TestClipboardDecodedImageUsesExistingPeerAuthorization(t *testing.T) {
	base := t.TempDir()
	if _, err := peercredentials.ProtectSecurityDirectory(base); err != nil {
		t.Fatal(err)
	}
	m, err := peerupdate.Open(base, localapi.AgentGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	peer := strings.Repeat("b", 64)
	if err := m.SetClipboardPeer(peer); err != nil {
		t.Fatal(err)
	}
	store := &stubTrustStore{}
	o := testOperationsWithTrust(t, store)
	o.updates = m
	request := func() localapi.ClipboardRequest {
		data := make([]byte, 44)
		binary.LittleEndian.PutUint32(data, 40)
		binary.LittleEndian.PutUint32(data[4:], 1)
		binary.LittleEndian.PutUint32(data[8:], 1)
		binary.LittleEndian.PutUint16(data[12:], 1)
		binary.LittleEndian.PutUint16(data[14:], 32)
		return localapi.ClipboardRequest{Action: "SYNC", Peer: peer, Format: "dib", Data: data}
	}
	revoked := time.Now()
	for _, records := range [][]truststore.PeerRecord{
		nil,
		{{Fingerprint: peer, Alias: "peer", RevokedAt: &revoked}},
	} {
		store.document.Peers = records
		if got, err := o.ClipboardDecodedImage(context.Background(), request()); err != nil || got.Code != "rejected" {
			t.Fatal("owned path bypassed trust", got.Code, err)
		}
		if _, id, _ := m.ClipboardInfo(peer); id != "" {
			t.Fatal("rejected image was published")
		}
	}
	store.document.Peers = []truststore.PeerRecord{{Fingerprint: peer, Alias: "peer"}}
	if got, err := o.ClipboardDecodedImage(context.Background(), request()); err != nil || got.Code != "ok" {
		t.Fatal("trusted selected peer could not send an image", got.Code, err)
	}
	if allowed, id, size := m.ClipboardInfo(peer); !allowed || id == "" || size != 44 {
		t.Fatal("accepted image was not published")
	}
}

func (s *clipboardCancellingTrust) List() (truststore.Document, error) {
	s.cancel() // Caller departs after the operation's first authorization check.
	return s.stubTrustStore.List()
}

func TestClipboardOperationPreservesCancellationAfterAuthorization(t *testing.T) {
	base := t.TempDir()
	if _, err := peercredentials.ProtectSecurityDirectory(base); err != nil {
		t.Fatal(err)
	}
	m, err := peerupdate.Open(base, 72)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	peer := strings.Repeat("b", 64)
	if err := m.SetClipboardPeer(peer); err != nil {
		t.Fatal(err)
	}
	text := "current copy"
	if _, err := m.SyncClipboard(peer, &text, ""); err != nil {
		t.Fatal(err)
	}
	_, id, size := m.ClipboardInfo(peer)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &clipboardCancellingTrust{stubTrustStore: stubTrustStore{document: truststore.Document{
		Peers: []truststore.PeerRecord{{Fingerprint: peer, Alias: "peer"}},
	}}, cancel: cancel}
	o := testOperationsWithTrust(t, store)
	o.updates = m
	obsolete := "cancelled new copy"
	result, err := o.Clipboard(ctx, localapi.ClipboardRequest{Action: "SYNC", Peer: peer, Text: &obsolete, LocalChanged: true})
	if err != nil || result.Code != "rejected" || ctx.Err() == nil {
		t.Fatal("cancelled operation was acknowledged", result.Code, err)
	}
	if _, after, afterSize := m.ClipboardInfo(peer); after != id || afterSize != size {
		t.Fatal("operation dropped request cancellation before publishing")
	}
}
