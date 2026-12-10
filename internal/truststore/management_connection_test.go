package truststore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/transport"
)

func TestPeerConnectionWithKeyAnchorUsesCurrentTrust(t *testing.T) {
	store, peer, want := managementConnectionFixture(t)
	if got, err := store.PeerConnectionWithKeyAnchor(peer, "target", time.Now()); err != nil || got != want {
		t.Fatal(got, err)
	}
	changed, err := store.SetConnection("target", ConnectionSettings{Address: "127.0.0.1:45873", Edge: "RIGHT"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.PeerConnectionWithKeyAnchor(peer, "target", time.Now()); err != nil || got != changed {
		t.Fatal("profile change not reflected", got, err)
	}
	cert := filepath.Join(store.directory, peerCertificateFilename(peer.CertificateSHA256))
	if err := os.Rename(cert, cert+".backup"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PeerConnectionWithKeyAnchor(peer, "target", time.Now()); !errors.Is(err, ErrPeerCertificateUnavailable) {
		t.Fatal("missing certificate", err)
	}
	if err := os.Rename(cert+".backup", cert); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Revoke(peer.CertificateSHA256, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PeerConnectionWithKeyAnchor(peer, "target", time.Now()); !errors.Is(err, ErrPeerNotFound) {
		t.Fatal("revoked device remained available", err)
	}
}

func managementConnectionFixture(t testing.TB) (*Store, transport.AuthenticatedPeerContext, ConnectionProfile) {
	t.Helper()
	now := time.Now().UTC()
	paths, _, _, err := productidentity.BootstrapWindows(t.TempDir(), now)
	if err != nil {
		t.Fatal(err)
	}
	identities, err := productidentity.New(paths.Identity)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := identities.OpenTransport(transport.AuthenticatedPeerListener, now)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := transport.AuthenticatedPeerFromCertificate(cert.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	store, err := New(paths.Trust)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ImportWithCertificate(peer, cert.Leaf.Raw, "target", false, now); err != nil {
		t.Fatal(err)
	}
	profile, err := store.SetConnection("target", ConnectionSettings{Address: "127.0.0.1:45872", Edge: "LEFT"})
	if err != nil {
		t.Fatal(err)
	}
	return store, peer, profile
}

func BenchmarkManagementTrust(b *testing.B) {
	store, peer, want := managementConnectionFixture(b)
	now := time.Now()
	for i := 1; i <= 2; i++ {
		record := transport.AuthenticatedPeerContext{CertificateSHA256: fmt.Sprintf("%064x", i), Role: peer.Role}
		if _, err := store.Import(record, fmt.Sprintf("other-%d", i), false, now); err != nil {
			b.Fatal(err)
		}
	}

	b.Run("separate_reads", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, anchorErr := store.PeerKeyAnchor(peer, time.Now())
			profile, err := store.Connection("target")
			if anchorErr != nil || err != nil || profile != want {
				b.Fatal(anchorErr, err, profile)
			}
			doc, err := store.List()
			if err != nil {
				b.Fatal(err)
			}
			found := false
			for _, record := range doc.Peers {
				if record.Fingerprint == peer.CertificateSHA256 && record.RevokedAt == nil {
					found = true
					break
				}
			}
			if !found {
				b.Fatal("paired device missing")
			}
		}
	})
	b.Run("single_snapshot", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			profile, err := store.PeerConnectionWithKeyAnchor(peer, "target", time.Now())
			if err != nil || profile != want {
				b.Fatal(profile, err)
			}
		}
	})
}
