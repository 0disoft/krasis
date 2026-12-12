package truststore

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConnectionPersistsWithoutChangingTrust(t *testing.T) {
	store := mustStore(t)
	peer, now := testPeer(), time.Now().UTC()
	if _, err := store.Import(peer, "peer", false, now); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(store.directory, storeFilename))
	if err != nil {
		t.Fatal(err)
	}
	settings := ConnectionSettings{Address: "192.168.1.2:4567", Edge: "RIGHT"}
	profile, err := store.SetConnection("peer", settings)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := New(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := reopened.Connection("peer")
	if err != nil || loaded != profile || loaded.Fingerprint != peer.CertificateSHA256 {
		t.Fatalf("profile = %+v, %v", loaded, err)
	}
	settings.Edge = "LEFT"
	if _, err := store.SetConnection("peer", settings); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(store.directory, storeFilename))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("connection settings changed trust")
	}
	if _, err := store.Revoke(peer.CertificateSHA256, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Connection("peer"); !errors.Is(err, ErrPeerNotFound) {
		t.Fatalf("revoked read: %v", err)
	}
	if _, err := store.SetConnection("peer", settings); !errors.Is(err, ErrPeerNotFound) {
		t.Fatalf("revoked write: %v", err)
	}
}

func TestEdgeEditPreservesAddressAndRejectsChangedIdentity(t *testing.T) {
	store := mustStore(t)
	peer := testPeer()
	if _, err := store.Import(peer, "peer", false, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetConnectionEdge("peer", peer.CertificateSHA256, "LEFT"); !errors.Is(err, ErrConnectionNotConfigured) {
		t.Fatal("missing profile created")
	}
	settings := ConnectionSettings{Address: "127.0.0.1:4567", Edge: "RIGHT"}
	if _, err := store.SetConnection("peer", settings); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetConnectionEdge("peer", strings.Repeat("b", 64), "LEFT"); err == nil {
		t.Fatal("changed identity accepted")
	}
	profile, err := store.SetConnectionEdge("peer", peer.CertificateSHA256, "LEFT")
	if err != nil || profile.Address != settings.Address || profile.Edge != "LEFT" {
		t.Fatalf("edge edit: %+v %v", profile, err)
	}
	if _, err := store.SetConnectionEdge("peer", peer.CertificateSHA256, "UP"); err == nil {
		t.Fatal("invalid edge accepted")
	}
}

func TestRearmPersistsWithoutChangingEdgeOrAddress(t *testing.T) {
	store := mustStore(t)
	peer := testPeer()
	if _, err := store.Import(peer, "peer", false, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	settings := ConnectionSettings{Address: "127.0.0.1:4567", Edge: "RIGHT"}
	if settings.Rearm() != 32 {
		t.Fatal("legacy default changed")
	}
	if _, err := store.SetConnection("peer", settings); err != nil {
		t.Fatal(err)
	}
	for _, distance := range []int32{32, 64, 128} {
		p, err := store.SetConnectionRearm("peer", peer.CertificateSHA256, distance)
		if err != nil || p.Rearm() != distance || p.Edge != settings.Edge || p.Address != settings.Address {
			t.Fatalf("rearm: %+v %v", p, err)
		}
	}
	for _, distance := range []int32{-1, 0, 1, 33, 256} {
		if _, err := store.SetConnectionRearm("peer", peer.CertificateSHA256, distance); err == nil {
			t.Fatal("invalid distance saved")
		}
	}
	p, err := store.SetConnectionEdge("peer", peer.CertificateSHA256, "LEFT")
	if err != nil || p.Rearm() != 128 {
		t.Fatal("edge edit reset rearm")
	}
	loaded, err := store.Connection("peer")
	if err != nil || loaded != p {
		t.Fatal("rearm not persisted")
	}
}

func TestConnectionRejectsAmbiguityMissingAndCorruption(t *testing.T) {
	store := mustStore(t)
	peer, now := testPeer(), time.Now().UTC()
	if _, err := store.Import(peer, "peer", true, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Connection("peer"); !errors.Is(err, ErrConnectionNotConfigured) {
		t.Fatalf("absent profile: %v", err)
	}
	settings := ConnectionSettings{Address: "127.0.0.1:4567", Edge: "LEFT"}
	if _, err := store.SetConnection("peer", settings); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.directory, connectionFilename(peer.CertificateSHA256))
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetConnection("peer", settings); err == nil {
		t.Fatal("corrupt file overwritten")
	}
	if _, err := store.Connection("peer"); err == nil {
		t.Fatal("corrupt file accepted")
	}
	peer.CertificateSHA256 = strings.Repeat("b", 64)
	if _, err := store.Import(peer, "peer", true, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetConnection("peer", settings); !errors.Is(err, ErrAliasAmbiguous) {
		t.Fatalf("ambiguous write: %v", err)
	}
	if _, err := store.Connection("peer"); !errors.Is(err, ErrAliasAmbiguous) {
		t.Fatalf("ambiguous read: %v", err)
	}
}

func TestConnectionSettingsValidateLocalNetworkBoundary(t *testing.T) {
	for _, address := range []string{"192.168.1.2:1234", "127.0.0.1:1234", "[::1]:1234", "[fd00::1]:1234"} {
		if err := (ConnectionSettings{Address: address, Edge: "LEFT"}).Validate(); err != nil {
			t.Errorf("%s: %v", address, err)
		}
	}
	for _, address := range []string{"example.com:1234", "8.8.8.8:1234", "0.0.0.0:1234", "[::]:1234", "192.168.1.2:0", "192.168.1.2", "[ff02::1]:1234", "[fe80::1%12]:1234", "[::ffff:8.8.8.8]:1234"} {
		if err := (ConnectionSettings{Address: address, Edge: "LEFT"}).Validate(); err == nil {
			t.Errorf("accepted %s", address)
		}
	}
	if err := (ConnectionSettings{Address: "127.0.0.1:1234", Edge: "TOP"}).Validate(); err == nil {
		t.Fatal("accepted unsupported edge")
	}
}

func TestVerticalPlacementLeavesLegacyProfileAndTrustByteIdentical(t *testing.T) {
	store := mustStore(t)
	peer := testPeer()
	if _, err := store.Import(peer, "peer", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	baseline, err := store.SetConnection("peer", ConnectionSettings{Address: "127.0.0.1:4567", Edge: "LEFT", RearmDistance: 64})
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		v, err := os.ReadFile(filepath.Join(store.directory, name))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	originalProfile, originalTrust := read(connectionFilename(peer.CertificateSHA256)), read(storeFilename)
	preview := "vertical-" + peer.CertificateSHA256 + ".edge"
	if err := os.WriteFile(filepath.Join(store.directory, preview), []byte("TOP\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if profile, _, edge, err := store.WorkspaceConnection("peer"); err != nil || profile != baseline || edge != "" {
		t.Fatal("old preview activation was not explicit", profile, edge, err)
	}
	if store.WorkspacePlacement(peer.CertificateSHA256) != "HORIZONTAL" || store.WorkspacePlacement(strings.Repeat("c", 64)) != "" {
		t.Fatal("advertised a preview selection or unrelated profile")
	}
	if _, err := store.SetWorkspaceVerticalEdge("peer", strings.Repeat("c", 64), "TOP"); !errors.Is(err, ErrPeerNotFound) {
		t.Fatal("wrong pinned device was accepted", err)
	}
	for _, edge := range []string{"TOP", "BOTTOM"} {
		actual, err := store.SetWorkspaceVerticalEdge("peer", peer.CertificateSHA256, edge)
		if err != nil || actual != baseline {
			t.Fatal(actual, err)
		}
		profile, record, side, err := store.WorkspaceConnection("peer")
		if err != nil || profile != baseline || record.Fingerprint != peer.CertificateSHA256 || side != edge || store.WorkspacePlacement(peer.CertificateSHA256) != edge {
			t.Fatal(profile, side, err)
		}
		legacy, err := store.Connection("peer")
		if err != nil || legacy != baseline || !bytes.Equal(originalProfile, read(connectionFilename(peer.CertificateSHA256))) || !bytes.Equal(originalTrust, read(storeFilename)) {
			t.Fatal("vertical edit rewrote legacy state", legacy, err)
		}
	}
	if _, err := store.SetWorkspaceHorizontalEdge("peer", peer.CertificateSHA256, "RIGHT"); err != nil {
		t.Fatal(err)
	}
	if string(read(preview)) != "TOP\n" {
		t.Fatal("older preview data was modified")
	}
	profile, _, side, err := store.WorkspaceConnection("peer")
	if err != nil || side != "" || profile.Edge != "RIGHT" || profile.Address != baseline.Address || profile.Rearm() != baseline.Rearm() {
		t.Fatal("return to horizontal did not preserve other settings", profile, side, err)
	}
}

func TestListenerHintSurvivesRestartAndHonorsTrust(t *testing.T) {
	store := mustStore(t)
	peer := testPeer()
	if _, err := store.Import(peer, "peer", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	p, err := store.SetConnection("peer", ConnectionSettings{Address: "192.168.5.9:45872", Edge: "RIGHT", RearmDistance: 128})
	if err != nil {
		t.Fatal(err)
	}
	digest := [32]byte{1, 2, 3}
	if _, err = store.ListenerHint("peer", p, &digest); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	if saved, err := reopened.ListenerHint("peer", p, nil); err != nil || saved != digest {
		t.Fatalf("hint %x %v", saved, err)
	}
	updated, err := reopened.SetConnectionAddress("peer", p.Fingerprint, p.Address, "192.168.5.44:45872")
	if err != nil || updated.Edge != p.Edge || updated.RearmDistance != 128 {
		t.Fatalf("layout: %+v %v", updated, err)
	}
	if _, err = reopened.ListenerHint("peer", p, &digest); !errors.Is(err, ErrConnectionChanged) {
		t.Fatalf("stale write: %v", err)
	}
	if _, err = reopened.Revoke(p.Fingerprint, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = reopened.ListenerHint("peer", updated, nil); !errors.Is(err, ErrPeerNotFound) {
		t.Fatalf("revoked: %v", err)
	}
}
