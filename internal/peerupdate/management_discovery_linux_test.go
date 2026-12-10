package peerupdate

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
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
	handler := listener.handler(connectID.CertificateSHA256, authorized)
	var oldTailRequests, alternateStatus, unpairedHTTP, probes atomic.Int32
	oldAddress, stopOld := serveManagementTest(t, ctx, "127.0.0.1:0", managementTestTLS(t, listenCert, connectCert, true), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == fileResumeDataPath && r.Header.Get(fileOffsetHeader) != "0" {
			oldTailRequests.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	_, port, _ := net.SplitHostPort(oldAddress)
	newAddress, _ := serveManagementTest(t, ctx, net.JoinHostPort("127.0.0.2", port), managementTestTLS(t, listenCert, connectCert, true), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/status" {
			alternateStatus.Add(1)
		}
		if r.URL.Path == fileResumeDataPath && r.Header.Get(fileOffsetHeader) != strconv.Itoa(fileChunkSize) {
			t.Errorf("resumed at offset %q, want %d", r.Header.Get(fileOffsetHeader), fileChunkSize)
		}
		handler.ServeHTTP(w, r)
	}))
	wrongAddress, _ := serveManagementTest(t, ctx, net.JoinHostPort("127.0.0.3", port), managementTestTLS(t, unpairedCert, connectCert, true), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unpairedHTTP.Add(1)
		handler.ServeHTTP(w, r)
	}))
	clientConfig := managementTestTLS(t, connectCert, listenCert, false)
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

func TestSharedManagementListenerMovesOnePeerAndKeepsTheOtherRoute(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	manager := openFileAgentGeneration(t, t.TempDir(), 612)
	manager.lanRetry = time.Now().Add(time.Hour) // Only use local TCP endpoints in this test.
	serverIdentity := managementTestIdentity(t, transport.AuthenticatedPeerListener)
	oldBind, oldAddress, newBind, newAddress := managementTestBindAddresses(t)

	var movingBind atomic.Value
	movingBind.Store(oldBind)
	authorize := func() bool { return true }
	start := func(resolve func() (string, error)) (string, string, *http.Client) {
		t.Helper()
		pair := managementTestIdentity(t, transport.AuthenticatedPeerConnector)
		id, err := transport.AuthenticatedPeerFromCertificate(pair.Leaf)
		if err != nil {
			t.Fatal(err)
		}
		key, err := transport.ProductKeyFingerprint(pair.Leaf)
		if err != nil {
			t.Fatal(err)
		}
		manager.Start(ctx, oldBind, id.CertificateSHA256, key, true, managementTestTLS(t, serverIdentity, pair, true), authorize, resolve)
		client := &http.Client{
			Transport: &http.Transport{
				TLSClientConfig:   managementTestTLS(t, pair, serverIdentity, false),
				DisableKeepAlives: true,
			},
			Timeout: 2 * time.Second,
		}
		t.Cleanup(client.CloseIdleConnections)
		return id.CertificateSHA256, key, client
	}
	steadyID, steadyKey, steady := start(nil)
	movingID, movingKey, moving := start(func() (string, error) { return movingBind.Load().(string), nil })

	listener := func(address string, keys ...string) *managementListener {
		manager.managementMu.Lock()
		defer manager.managementMu.Unlock()
		group := manager.managementListeners[address]
		if group == nil || group.closing || len(group.peers) != len(keys) {
			return nil
		}
		for _, key := range keys {
			if group.peers[key] == nil {
				return nil
			}
		}
		return group
	}
	status := func(client *http.Client, address, peer string, generation int) {
		t.Helper()
		data, err := json.Marshal(PeerInfo{Protocol: 2, Generation: generation})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+address+"/v2/status", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		info, err := readPeerInfo(response.Body)
		if err != nil || response.StatusCode != http.StatusOK || info.Generation != 612 {
			t.Fatalf("status response = %d, generation = %d, error = %v", response.StatusCode, info.Generation, err)
		}
		if got := manager.InspectPeer(peer, time.Now()); got.State != "ONLINE" || got.Generation != generation {
			t.Fatalf("status was not routed to its paired identity: %+v", got)
		}
	}
	var shared *managementListener
	waitManagementTest(t, ctx, "both peer routes on one listener", func() bool {
		shared = listener(oldAddress, steadyKey, movingKey)
		return shared != nil
	})
	status(steady, oldAddress, steadyID, 611)
	status(moving, oldAddress, movingID, 612)

	movingBind.Store(newBind)
	waitManagementTest(t, ctx, "only the moving route to retire", func() bool {
		return listener(oldAddress, steadyKey) != nil
	})
	status(steady, oldAddress, steadyID, 613)
	waitManagementTest(t, ctx, "the moving peer's listener on the new address", func() bool {
		return listener(newAddress, movingKey) != nil
	})
	if listener(oldAddress, steadyKey) != shared {
		t.Fatal("moving one peer replaced the other peer's shared listener")
	}
	status(moving, newAddress, movingID, 614)
	if got := manager.InspectPeer(steadyID, time.Now()); got.Generation != 613 {
		t.Fatalf("moving peer altered the stationary peer's observation: %+v", got)
	}
	status(steady, oldAddress, steadyID, 615)
}

func managementTestBindAddresses(t *testing.T) (oldBind, oldStatus, newBind, newStatus string) {
	t.Helper()
	for range 8 {
		first, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		port := first.Addr().(*net.TCPAddr).Port
		next, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 2), Port: port})
		_ = first.Close()
		if err == nil {
			_ = next.Close()
			return net.JoinHostPort("127.0.0.1", strconv.Itoa(port-1)), first.Addr().String(),
				net.JoinHostPort("127.0.0.2", strconv.Itoa(port-1)), next.Addr().String()
		}
	}
	t.Fatal("could not reserve a management port on both loopback addresses")
	return "", "", "", ""
}

func managementTestTLS(t *testing.T, local, remote tls.Certificate, server bool) *tls.Config {
	t.Helper()
	cfg, err := transport.NewProductKeyTLSConfig(func() (tls.Certificate, error) { return local, nil }, remote.Leaf, server, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return managementTLSConfig(cfg)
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
