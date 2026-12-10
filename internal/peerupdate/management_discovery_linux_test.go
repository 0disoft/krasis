package peerupdate

import (
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/transport"
)

func TestManagementLANRediscoveryResumesSamePairedTransfer(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()

	connector := openFileAgentGeneration(t, t.TempDir(), 612)
	listener := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	connectCert := managementTestIdentity(t, transport.AuthenticatedPeerConnector)
	listenCert := managementTestIdentity(t, transport.AuthenticatedPeerListener)
	unpairedCert := managementTestIdentity(t, transport.AuthenticatedPeerListener)
	connectID, err := transport.AuthenticatedPeerFromCertificate(connectCert.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	listenID, err := transport.AuthenticatedPeerFromCertificate(listenCert.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	authorized := func() bool { return true }
	config := func(local, remote tls.Certificate, server bool) *tls.Config {
		t.Helper()
		cfg, err := transport.NewProductKeyTLSConfig(func() (tls.Certificate, error) { return local, nil }, remote.Leaf, server, func() error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return managementTLSConfig(cfg)
	}
	handler := listener.handler(connectID.CertificateSHA256, authorized)
	var oldTailRequests, alternateStatus, unpairedHTTP, probes atomic.Int32
	oldAddress, stopOld := serveManagementTest(t, ctx, "127.0.0.1:0", config(listenCert, connectCert, true), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == fileResumeDataPath && r.Header.Get(fileOffsetHeader) != "0" {
			oldTailRequests.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	_, port, _ := net.SplitHostPort(oldAddress)
	newAddress, _ := serveManagementTest(t, ctx, net.JoinHostPort("127.0.0.2", port), config(listenCert, connectCert, true), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/status" {
			alternateStatus.Add(1)
		}
		if r.URL.Path == fileResumeDataPath && r.Header.Get(fileOffsetHeader) != strconv.Itoa(fileChunkSize) {
			t.Errorf("resumed at offset %q, want %d", r.Header.Get(fileOffsetHeader), fileChunkSize)
		}
		handler.ServeHTTP(w, r)
	}))
	wrongAddress, _ := serveManagementTest(t, ctx, net.JoinHostPort("127.0.0.3", port), config(unpairedCert, connectCert, true), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unpairedHTTP.Add(1)
		handler.ServeHTTP(w, r)
	}))
	clientConfig := config(connectCert, listenCert, false)
	peer, sender := listenID.CertificateSHA256, connectID.CertificateSHA256
	done := make(chan struct{})
	go func() {
		defer close(done)
		connector.runManagementConnector(ctx, oldAddress, peer, clientConfig, authorized, func(_ context.Context, wantedPort string) ([]string, error) {
			probes.Add(1)
			if wantedPort != port {
				t.Errorf("discovering port %s, want %s", wantedPort, port)
			}
			return []string{wrongAddress, newAddress}, nil
		})
	}()
	defer func() { cancel(); <-done }()

	waitManagementTest(t, ctx, "the saved address to advertise file support", func() bool {
		return connector.InspectWorkspace(peer, time.Now()).Capabilities.DeviceFileResume
	})
	want := append(bytes.Repeat([]byte{19}, fileChunkSize), []byte("tail after the address changed")...)
	source := filepath.Join(t.TempDir(), "moving-peer.bin")
	if err := os.WriteFile(source, want, 0600); err != nil {
		t.Fatal(err)
	}
	if code := connector.OfferFile(ctx, peer, source, authorized); code != "ok" {
		t.Fatal(code)
	}
	job := connector.FileTransfersWithProgress().Outgoing
	folder := t.TempDir()
	waitManagementTest(t, ctx, "file offer on the saved address", func() bool {
		view := listener.FileTransfersWithProgress()
		return len(view.Incoming) == 1 && view.Incoming[0].ID == job.ID
	})
	if code := listener.DecideFile(sender, job.ID, "ACCEPT", folder, authorized); code != "ok" {
		t.Fatal(code)
	}
	waitManagementTest(t, ctx, "a verified first chunk on the saved address", func() bool {
		receipt := listener.files.frameMode(sender, true, job.ID).Receipt
		return receipt != nil && receipt.Offset != nil && *receipt.Offset == fileChunkSize && oldTailRequests.Load() > 0
	})
	if alternateStatus.Load() != 0 || probes.Load() != 0 {
		t.Fatal("LAN fallback ran with the saved management address healthy")
	}
	stopOld()

	waitManagementTest(t, ctx, "the same job to finish after rediscovery", func() bool {
		outgoing := connector.FileTransfersWithProgress().Outgoing
		return outgoing != nil && outgoing.ID == job.ID && outgoing.State == fileDone
	})
	actual, err := os.ReadFile(filepath.Join(folder, receivedDirectory, job.Name))
	if err != nil || !bytes.Equal(actual, want) {
		t.Fatal("saved file differs from source", err)
	}
	if probes.Load() != 1 || alternateStatus.Load() < 1 || unpairedHTTP.Load() != 0 {
		t.Fatalf("discovery rounds=%d authenticated status=%d unpaired HTTP=%d", probes.Load(), alternateStatus.Load(), unpairedHTTP.Load())
	}
}

func managementTestIdentity(t *testing.T, role transport.AuthenticatedPeerRole) tls.Certificate {
	t.Helper()
	base := t.TempDir()
	if _, err := peercredentials.ProtectSecurityDirectory(base); err != nil {
		t.Fatal(err)
	}
	store, err := productidentity.New(filepath.Join(base, "identity"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, _, err := store.OpenOrCreate(now); err != nil {
		t.Fatal(err)
	}
	cert, err := store.OpenTransport(role, now)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func serveManagementTest(t *testing.T, ctx context.Context, address string, cfg *tls.Config, handler http.Handler) (string, func()) {
	t.Helper()
	listener, err := listenAuxiliary(address, cfg)
	if err != nil {
		t.Fatal(err)
	}
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		serveAuxiliary(run, newAuxiliaryHTTPServer(handler), listener)
	}()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	return listener.Addr().String(), stop
}

func waitManagementTest(t *testing.T, ctx context.Context, condition string, ready func() bool) {
	t.Helper()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !ready() {
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", condition, ctx.Err())
		case <-tick.C:
		}
	}
}
