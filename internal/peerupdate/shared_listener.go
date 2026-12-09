package peerupdate

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"time"

	"github.com/0disoft/krasis/internal/transport"
)

type managementPeer struct {
	config     *tls.Config
	authorized func() bool
	handler    http.Handler
}

type managementListener struct {
	peers   map[string]*managementPeer
	closing bool
	cancel  context.CancelFunc
	done    chan struct{}
}

// A PC can pair as the listener with several devices on the same address.
// Route each handshake and HTTP request by the presented paired product key.
func (m *Manager) runSharedManagement(ctx context.Context, address, peer, anchorKey string, config *tls.Config, authorized func() bool) {
	address, err := auxiliaryAddress(address)
	if err != nil || anchorKey == "" || config.VerifyConnection == nil || config.GetCertificate == nil {
		return
	}
	route := &managementPeer{config: config, authorized: func() bool { return ctx.Err() == nil && authorized() }}
	route.handler = m.handler(peer, route.authorized)
	m.managementMu.Lock()
	if m.managementListeners == nil {
		m.managementListeners = make(map[string]*managementListener)
	}
	group := m.managementListeners[address]
	if group != nil && group.closing {
		m.managementMu.Unlock()
		return
	}
	if group == nil {
		group, err = m.startManagementListener(address, config)
		if err != nil {
			m.managementMu.Unlock()
			return
		}
		m.managementListeners[address] = group
	}
	group.peers[anchorKey] = route
	m.managementMu.Unlock()

	select {
	case <-ctx.Done():
	case <-group.done:
	}
	m.managementMu.Lock()
	if group.peers[anchorKey] == route {
		delete(group.peers, anchorKey)
	}
	last := len(group.peers) == 0
	if last {
		// A concurrent worker retries after the listener releases the port.
		group.closing = true
		group.cancel()
	}
	m.managementMu.Unlock()
	if last {
		<-group.done
		m.managementMu.Lock()
		if m.managementListeners[address] == group {
			delete(m.managementListeners, address)
		}
		m.managementMu.Unlock()
	}
}

// Caller holds managementMu until registration is complete.
func (m *Manager) startManagementListener(address string, template *tls.Config) (*managementListener, error) {
	ctx, stop := context.WithCancel(context.Background())
	group := &managementListener{peers: make(map[string]*managementPeer), cancel: stop, done: make(chan struct{})}
	cfg := managementTLSConfig(template)
	routeFor := func(state tls.ConnectionState) *managementPeer {
		if len(state.PeerCertificates) != 1 {
			return nil
		}
		key, err := transport.ProductKeyFingerprint(state.PeerCertificates[0])
		if err != nil {
			return nil
		}
		m.managementMu.Lock()
		defer m.managementMu.Unlock()
		return group.peers[key]
	}
	cfg.GetCertificate = func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		m.managementMu.Lock()
		candidates := make([]*managementPeer, 0, len(group.peers))
		for _, route := range group.peers {
			candidates = append(candidates, route)
		}
		m.managementMu.Unlock()
		for _, route := range candidates {
			if cert, err := route.config.GetCertificate(hello); err == nil {
				return cert, nil
			}
		}
		return nil, errors.New("management identity unavailable")
	}
	cfg.VerifyConnection = func(state tls.ConnectionState) error {
		route := routeFor(state)
		if route == nil || !route.authorized() {
			return ErrDenied
		}
		return route.config.VerifyConnection(state)
	}
	listener, err := listenAuxiliaryLimit(address, cfg, maxAuxiliaryConnections*4)
	if err != nil {
		stop()
		return nil, err
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			if route := routeFor(*r.TLS); route != nil {
				route.handler.ServeHTTP(w, r)
				return
			}
		}
		w.WriteHeader(http.StatusForbidden)
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 90 * time.Second,
		WriteTimeout: 90 * time.Second, IdleTimeout: auxiliaryIdleTimeout, MaxHeaderBytes: 4096}
	go func() {
		defer close(group.done)
		serveAuxiliary(ctx, server, listener)
	}()
	return group, nil
}
