package peerupdate

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/peerdiscovery"
)

// Serve uses the existing paired TLS roles on the adjacent TCP port. Both roles
// can send: a listener offers a download, a connector uploads. No new messages
// enter the latency-sensitive input connection, including when peers are old.
func (m *Manager) Run(ctx context.Context, address, peer string, listener bool, config *tls.Config, authorized func() bool) {
	address, err := auxiliaryAddress(address)
	if err != nil {
		return
	}
	cfg := managementTLSConfig(config)
	if listener {
		ln, err := listenAuxiliary(address, cfg)
		if err != nil {
			return
		}
		s := newAuxiliaryHTTPServer(m.handler(peer, authorized))
		serveAuxiliary(ctx, s, ln)
		return
	}
	m.runManagementConnector(ctx, address, peer, cfg, authorized, peerdiscovery.DiscoverManagement)
}

func (m *Manager) runManagementAt(ctx context.Context, address, peer string, cfg *tls.Config, authorized func() bool, recoverAddress func(context.Context, *http.Client, string) string) string {
	t := &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true, DisableCompression: true, MaxConnsPerHost: 1, ResponseHeaderTimeout: 5 * time.Second, TLSHandshakeTimeout: 5 * time.Second, Proxy: nil}
	defer t.CloseIdleConnections()
	client := &http.Client{Transport: t, Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// Launch/status use a separate connection and worker. A file transfer must
	// never consume a launch request's response deadline.
	controlTransport := newControlTransport(t)
	defer controlTransport.CloseIdleConnections()
	controlClient := &http.Client{Transport: controlTransport, Timeout: 30 * time.Second, CheckRedirect: client.CheckRedirect}
	controlCtx, stopControl := context.WithCancel(ctx)
	appReady := make(chan struct{})
	controlDone := make(chan struct{})
	go func() {
		defer close(controlDone)
		m.runAppOpenControl(controlCtx, controlClient, address, peer, authorized, appReady)
	}()
	defer func() { stopControl(); <-controlDone }()
	clipboardTransport := t.Clone()
	clipboardTransport.DisableKeepAlives = false
	clipboardTransport.MaxIdleConnsPerHost = 1
	clipboardTransport.IdleConnTimeout = 15 * time.Second
	defer clipboardTransport.CloseIdleConnections()
	clipboardClient := &http.Client{Transport: clipboardTransport, Timeout: 75 * time.Second, CheckRedirect: client.CheckRedirect}
	clipboardCtx, stopClipboard := context.WithCancel(ctx)
	clipboardDone := make(chan struct{})
	go func() {
		defer close(clipboardDone)
		m.runClipboardControl(clipboardCtx, clipboardClient, controlClient, address, peer, authorized)
	}()
	defer func() { stopClipboard(); <-clipboardDone }()
	diagnosticTransport := newControlTransport(t)
	defer diagnosticTransport.CloseIdleConnections()
	diagnosticClient := &http.Client{Transport: diagnosticTransport, Timeout: diagnosticPollTimeout, CheckRedirect: client.CheckRedirect}
	diagnosticCtx, stopDiagnostic := context.WithCancel(ctx)
	diagnosticDone := make(chan struct{})
	go func() {
		defer close(diagnosticDone)
		m.runDiagnosticControl(diagnosticCtx, diagnosticClient, address, peer, authorized)
	}()
	defer func() { stopDiagnostic(); <-diagnosticDone }()
	if m.generation >= FileTransferGeneration {
		fileTransport := newControlTransport(t)
		defer fileTransport.CloseIdleConnections()
		chunkTransport := newControlTransport(t)
		chunkTransport.MaxConnsPerHost = 2
		chunkTransport.ResponseHeaderTimeout = fileVerifyTimeout
		defer chunkTransport.CloseIdleConnections()
		chunkClient := &http.Client{Transport: chunkTransport, Timeout: fileVerifyTimeout, CheckRedirect: client.CheckRedirect}
		fileClient := &http.Client{Transport: fileTransport, Timeout: 80 * time.Second, CheckRedirect: client.CheckRedirect}
		fileCtx, stopFiles := context.WithCancel(ctx)
		fileDone := make(chan struct{})
		go func() {
			defer close(fileDone)
			m.runDeviceFileControl(fileCtx, fileClient, chunkClient, address, peer, authorized)
		}()
		defer func() { stopFiles(); <-fileDone }()
	}
	shelfTransport := t.Clone()
	defer shelfTransport.CloseIdleConnections()
	shelfClient := &http.Client{Transport: shelfTransport, CheckRedirect: client.CheckRedirect}
	shelfCtx, stopShelf := context.WithCancel(ctx)
	var shelfBusy atomic.Bool
	var shelfWorkers sync.WaitGroup
	defer func() { stopShelf(); shelfWorkers.Wait() }()
	// One status exchange per tick supplies both workers. Never queue a
	// stale preflight behind an ongoing transfer or a slow app request.
	bundleReady := make(chan struct{})
	bundleCtx, stopBundle := context.WithCancel(ctx)
	bundleDone := make(chan struct{})
	go func() {
		defer close(bundleDone)
		m.runBundleControl(bundleCtx, client, address, peer, authorized, bundleReady)
	}()
	defer func() { stopBundle(); <-bundleDone }()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ""
		case <-ticker.C:
			if !authorized() {
				continue
			}
			statusData, _ := json.Marshal(m.maintenanceStatusInfo(peer, false))
			statusCtx, cancelStatus := context.WithTimeout(ctx, 6*time.Second)
			statusRequest, _ := http.NewRequestWithContext(statusCtx, http.MethodPost, "https://"+address+"/v2/status", bytes.NewReader(statusData))
			statusRequest.Header.Set("Content-Type", "application/json")
			statusOK, transportFailure := m.exchangeStatusResult(controlClient, statusRequest, peer)
			cancelStatus()
			if transportFailure {
				if recovered := recoverAddress(ctx, controlClient, address); recovered != "" {
					return recovered
				}
			}
			if !statusOK {
				continue
			}
			if m.generation >= ShelfGeneration {
				m.mu.Lock()
				pending := m.shelf.request != nil && m.shelf.request.Peer == peer || m.shelf.send != nil && m.shelf.send.Peer == peer && m.peers[peer].info.ShelfWant == m.shelf.send.ID
				m.mu.Unlock()
				if pending && shelfBusy.CompareAndSwap(false, true) {
					shelfWorkers.Go(func() {
						defer shelfBusy.Store(false)
						m.exchangeShelf(shelfCtx, shelfClient, address, peer, authorized)
					})
				}
			}
			select {
			case appReady <- struct{}{}:
			default:
			}
			select {
			case bundleReady <- struct{}{}:
			default:
			}
		}
	}
}

func (m *Manager) runBundleControl(ctx context.Context, client *http.Client, address, peer string, authorized func() bool, ready <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ready:
			if ctx.Err() != nil || !authorized() {
				continue
			}
			if offer := m.offered(peer); offer != nil {
				progress := &progressReader{Reader: offer.reader, update: func(n int64) { m.progress(peer, offer.id, "SENDING", n, offer.size) }}
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+address+"/v1/bundle", &offerRequestBody{Reader: progress, lease: offer})
				if err != nil {
					offer.Close()
					continue
				}
				req.ContentLength = offer.size
				req.Header.Set("X-Krasis-ID", offer.id)
				req.Header.Set("X-Krasis-SHA256", offer.hash)
				req.Header.Set("Content-Type", "application/zip")
				resp, err := client.Do(req)
				state := "TRANSFER_UNKNOWN"
				if err == nil {
					if resp.StatusCode == http.StatusOK {
						state = "DELIVERED"
					} else if resp.StatusCode == http.StatusForbidden {
						state = "PEER_NOT_ALLOWED"
					} else {
						state = wireResult(resp.Header.Get("X-Krasis-Result"))
					}
					resp.Body.Close()
				}
				m.sent(peer, offer.id, state)
				continue
			}
			if !m.permitted(peer) {
				continue
			}
			if status := m.Status(); status.State == "STAGED" && status.Peer == peer {
				ack, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+address+"/v1/receipt", nil)
				ack.Header.Set("X-Krasis-ID", status.ID)
				ack.Header.Set("X-Krasis-Result", "DELIVERED")
				if response, e := client.Do(ack); e == nil {
					if response.StatusCode == http.StatusOK && authorized() {
						m.ready(peer, status.ID)
					}
					response.Body.Close()
				}
				continue
			}
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+address+"/v1/bundle", nil)
			resp, err := client.Do(req)
			if err != nil {
				continue
			}
			if resp.StatusCode != http.StatusOK {
				resp.Body.Close()
				continue
			}
			id := resp.Header.Get("X-Krasis-ID")
			err = m.receive(peer, id, resp.Header.Get("X-Krasis-SHA256"), resp.Body, authorized)
			resp.Body.Close()
			if !validID(id, 32) {
				continue
			}
			ack, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+address+"/v1/receipt", nil)
			ack.Header.Set("X-Krasis-ID", id)
			if err == nil {
				ack.Header.Set("X-Krasis-Result", "DELIVERED")
			} else {
				ack.Header.Set("X-Krasis-Result", FailureCode(err))
			}
			if r, e := client.Do(ack); e == nil {
				if r.StatusCode == http.StatusOK && err == nil && authorized() {
					m.ready(peer, id)
				}
				r.Body.Close()
			}
		}
	}
}

func auxiliaryAddress(address string) (string, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", err
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n >= 65535 {
		return "", errors.New("invalid management port")
	}
	return net.JoinHostPort(host, strconv.Itoa(n+1)), nil
}

func managementTLSConfig(config *tls.Config) *tls.Config {
	cfg := config.Clone()
	cfg.NextProtos = []string{"http/1.1"}
	cfg.SessionTicketsDisabled = true
	return cfg
}

func newAuxiliaryHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       90 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       auxiliaryIdleTimeout,
		MaxHeaderBytes:    4096,
		// net/http includes peer addresses and unfiltered errors in its log.
		ErrorLog: log.New(io.Discard, "", 0),
	}
}

func serveAuxiliary(ctx context.Context, server *http.Server, listener net.Listener) {
	defer listener.Close()
	// Serve closes its listener on an accept error, but leaves accepted sockets
	// running. Close those sockets on every exit, not only context cancellation.
	defer server.Close()
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	defer stop()
	_ = server.Serve(listener)
}

type auxiliaryRequestLane uint8

const (
	auxiliaryBundleLane auxiliaryRequestLane = iota
	auxiliaryControlLane
	auxiliaryClipboardLane
	auxiliaryClipboardStatusLane
	auxiliaryDiagnosticLane
	auxiliaryDeviceFileLane
	auxiliaryFileChunkLane
	auxiliaryShelfLane
	auxiliaryLaneCount
)

// Each independent lane admits one request without queuing another behind it.
const auxiliaryLaneConcurrency = 1

func auxiliaryLaneForPath(path string) auxiliaryRequestLane {
	if route := deviceFileRouteForPath(path); route.minimumGeneration != 0 {
		if route.resumable && !route.control {
			return auxiliaryFileChunkLane
		}
		return auxiliaryDeviceFileLane
	}
	switch path {
	case shelfPath:
		return auxiliaryShelfLane
	case appOpenPath, peerConnectPath, "/v2/status":
		return auxiliaryControlLane
	case "/v1/clipboard":
		return auxiliaryClipboardLane
	case clipboardStatusPath:
		return auxiliaryClipboardStatusLane
	case "/v1/diagnostic-transfer", "/v1/diagnostic-request":
		return auxiliaryDiagnosticLane
	default:
		return auxiliaryBundleLane
	}
}

// Server.Close does not join handlers. Keep the root alive through authorization,
// body reads, storage and callbacks, including when shutdown starts mid-request.
func (m *Manager) admitAuxiliaryRequest() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false
	}
	m.workers.Add(1)
	return true
}

func (m *Manager) handler(peer string, authorized func() bool) http.Handler {
	var gates [auxiliaryLaneCount]chan struct{}
	for i := range gates {
		gates[i] = make(chan struct{}, auxiliaryLaneConcurrency)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !m.admitAuxiliaryRequest() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		defer m.workers.Done()
		// TLS config verifies the one pinned certificate. Recheck current trust
		// on every request, not just the handshake. Input state is independent.
		if !authorized() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		requestGate := gates[auxiliaryLaneForPath(r.URL.Path)]
		select {
		case requestGate <- struct{}{}:
			defer func() { <-requestGate }()
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.URL.RawQuery != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.serveAuxiliaryRequest(w, r, peer, authorized)
	})
}

// Admission, live trust, lane availability and query validation precede dispatch.
func (m *Manager) serveAuxiliaryRequest(w http.ResponseWriter, r *http.Request, peer string, authorized func() bool) {
	switch {
	case r.URL.Path == shelfPath:
		m.shelfHTTP(w, r, peer, authorized)
	case deviceFileRouteForPath(r.URL.Path).minimumGeneration != 0:
		m.deviceFileHTTP(w, r, peer, authorized)
	case r.URL.Path == peerConnectPath:
		m.peerConnectHTTP(w, r, peer, authorized)
	case r.URL.Path == clipboardStatusPath:
		m.clipboardStatusHTTP(w, r, peer, authorized)
	case r.URL.Path == appOpenPath:
		m.appOpenHTTP(w, r, peer, authorized)
	case r.URL.Path == "/v1/clipboard":
		m.clipboardHTTP(w, r, peer, authorized)
	case r.URL.Path == "/v1/diagnostic-transfer":
		m.diagnosticHTTP(w, r, peer, authorized)
	case r.URL.Path == "/v1/diagnostic-request":
		m.diagnosticRequestHTTP(w, r, peer, authorized)
	case r.URL.Path == "/v2/status" && r.Method == http.MethodPost:
		m.statusHTTP(w, r, peer)
	case r.URL.Path == "/v1/bundle" && r.Method == http.MethodGet:
		m.bundleHTTP(w, r, peer)
	case r.URL.Path == "/v1/bundle" && r.Method == http.MethodPost:
		m.receiveBundleHTTP(w, r, peer, authorized)
	case r.URL.Path == "/v1/receipt" && r.Method == http.MethodPost:
		m.receiptHTTP(w, r, peer)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (m *Manager) statusHTTP(w http.ResponseWriter, r *http.Request, peer string) {
	if r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	info, err := readPeerInfo(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	m.observePeerExchange(peer, info, time.Time{}, true)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(m.maintenanceStatusInfo(peer, true))
}

func (m *Manager) bundleHTTP(w http.ResponseWriter, r *http.Request, peer string) {
	if r.ContentLength != 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	offer := m.offered(peer)
	if offer == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	defer offer.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Krasis-ID", offer.id)
	w.Header().Set("X-Krasis-SHA256", offer.hash)
	w.Header().Set("Content-Length", strconv.FormatInt(offer.size, 10))
	progress := &progressReader{Reader: offer.reader, update: func(n int64) { m.progress(peer, offer.id, "SENDING", n, offer.size) }}
	_, _ = io.Copy(w, progress)
}

func bundleReceiveHTTPStatus(err error) int {
	switch {
	case errors.Is(err, ErrDenied):
		return http.StatusForbidden
	case errors.Is(err, ErrBusy):
		return http.StatusConflict
	case err != nil:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusOK
	}
}

func (m *Manager) receiveBundleHTTP(w http.ResponseWriter, r *http.Request, peer string, authorized func() bool) {
	if r.Header.Get("Content-Type") != "application/zip" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	err := m.receive(peer, r.Header.Get("X-Krasis-ID"), r.Header.Get("X-Krasis-SHA256"), r.Body, authorized)
	if err != nil {
		w.Header().Set("X-Krasis-Result", FailureCode(err))
		w.WriteHeader(bundleReceiveHTTPStatus(err))
		return
	}
	w.WriteHeader(http.StatusOK)
	if http.NewResponseController(w).Flush() == nil && authorized() {
		m.ready(peer, r.Header.Get("X-Krasis-ID"))
	}
}

func (m *Manager) receiptHTTP(w http.ResponseWriter, r *http.Request, peer string) {
	if r.ContentLength != 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	result := r.Header.Get("X-Krasis-Result")
	if result != wireResult(result) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	m.sent(peer, r.Header.Get("X-Krasis-ID"), result)
	w.WriteHeader(http.StatusOK)
}
