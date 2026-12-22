package residentagent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/peerdiscovery"
	"github.com/0disoft/krasis/internal/truststore"
)

// Track the originally selected NIC. Never widen a saved bind to wildcard or
// silently move it to another adapter when the original interface disappears.
func interfaceForAddress(address string) int {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return 0
	}
	ip := net.ParseIP(host)
	if ip.To4() == nil || !ip.IsPrivate() {
		return 0
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return 0
	}
	for _, adapter := range interfaces {
		addresses, err := adapter.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addresses {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
				return adapter.Index
			}
		}
	}
	return 0
}

func chooseInterfaceAddress(address string, addresses []net.Addr) (string, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", err
	}
	ip := net.ParseIP(host)
	if ip.To4() == nil || !ip.IsPrivate() {
		return address, nil
	}
	var candidates []string
	for _, a := range addresses {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if n.IP.Equal(ip) {
			return address, nil
		}
		if n.IP.To4() != nil && n.IP.IsPrivate() {
			candidates = append(candidates, n.IP.String())
		}
	}
	if len(candidates) != 1 {
		return "", errors.New("selected interface has no unique private address")
	}
	return net.JoinHostPort(candidates[0], port), nil
}

func resolveInterfaceAddress(address string, index int) (string, error) {
	if index == 0 {
		return address, nil
	}
	adapter, err := net.InterfaceByIndex(index)
	if err != nil || adapter.Flags&net.FlagUp == 0 {
		return "", errors.New("selected interface unavailable")
	}
	addresses, err := adapter.Addrs()
	if err != nil {
		return "", err
	}
	return chooseInterfaceAddress(address, addresses)
}

type listenerHint func(truststore.ConnectionProfile, *[32]byte) ([32]byte, error)

type productListen struct {
	hint                 listenerHint
	mu                   sync.Mutex
	listener             agent.ConnectionSource
	advertisement        io.Closer
	address, fingerprint string
	index                int
	bind                 func(string) (agent.ConnectionSource, error)
	load                 func() (truststore.ConnectionProfile, error)
	save                 func(truststore.ConnectionProfile, string) error
	resolve              func(string, int) (string, error)
	observe              func(string)
	ctx                  context.Context
	cancel               context.CancelFunc
	done                 chan struct{}
	closed               bool
	invalidated          bool
	pathChanged          <-chan struct{}
}

func newProductListen(ctx context.Context, p truststore.ConnectionProfile, config *tls.Config, load func() (truststore.ConnectionProfile, error), save func(truststore.ConnectionProfile, string) error, observe func(string), hint listenerHint, pathChanged <-chan struct{}, anchors ...*x509.Certificate) (*productListen, error) {
	if err := p.ConnectionSettings.Validate(); err != nil {
		return nil, err
	}
	if config == nil {
		return nil, errors.New("listener TLS config is required")
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &productListen{pathChanged: pathChanged, hint: hint, address: p.Address, fingerprint: p.Fingerprint, index: interfaceForAddress(p.Address), load: load, save: save, resolve: resolveInterfaceAddress, observe: observe, ctx: ctx, cancel: cancel, done: make(chan struct{})}
	s.bind = func(address string) (agent.ConnectionSource, error) {
		listener, err := agent.NewListenSource(address, config, anchors...)
		if err != nil {
			return nil, err
		}
		listener.SetAuthenticationFailureObserver(func(code string) { s.event("preauth_" + code) })
		return listener, nil
	}
	go s.watch()
	return s, nil
}

func (s *productListen) event(code string) {
	if s.observe != nil {
		s.observe(code)
	}
}

// Wake a pending accept and retire the socket before the next bind. A watcher
// or failed accept from an older listener must leave its replacement alone.
func (s *productListen) invalidate(listener agent.ConnectionSource) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.listener != listener || s.invalidated {
		return
	}
	s.invalidated = true
	_ = listener.Close()
	if s.advertisement != nil {
		_ = s.advertisement.Close()
		s.advertisement = nil
	}
}

func (s *productListen) watch() {
	defer close(s.done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		case <-s.pathChanged:
		}
		s.mu.Lock()
		address, index, listener := s.address, s.index, s.listener
		s.mu.Unlock()
		if listener == nil {
			continue
		}
		updated, err := s.resolve(address, index)
		if err != nil || updated != address {
			s.invalidate(listener)
		}
	}
}

func (s *productListen) Next(ctx context.Context) (agent.Connection, error) {
	listener, err := s.listenerForAttempt(ctx)
	if err != nil {
		return nil, err
	}
	connection, err := listener.Next(ctx)
	var acceptErr *agent.ListenAcceptError
	if errors.As(err, &acceptErr) {
		s.invalidate(listener)
	}
	return connection, err
}

func (s *productListen) listenerForAttempt(ctx context.Context) (agent.ConnectionSource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.closed || s.ctx.Err() != nil {
		return nil, context.Canceled
	}
	p, err := s.load()
	if errors.Is(err, agent.ErrSessionTrustMissing) || errors.Is(err, agent.ErrSessionTrustRevoked) {
		return nil, err
	}
	if err != nil || p.Fingerprint != s.fingerprint {
		return nil, errors.New("listener profile unavailable or peer changed")
	}
	index := s.index
	if p.Address != s.address {
		index = interfaceForAddress(p.Address)
	}
	// An interface index is only valid for one OS enumeration. After
	// suspend or a failed bind, re-evaluate a saved or locally confirmed hint.
	if index == 0 || s.invalidated || s.listener == nil {
		if restored := s.restoredAdapter(p); restored != 0 {
			index = restored
		}
	}
	address, err := s.resolve(p.Address, index)
	if err != nil {
		s.event("address_listener_bind_failed")
		return nil, err
	}
	if s.listener != nil && !s.invalidated && address == s.address {
		return s.listener, nil
	}
	if err := errors.Join(ctx.Err(), s.ctx.Err()); err != nil {
		return nil, err
	}
	listener, err := s.bind(address)
	if err != nil {
		s.event("address_listener_bind_failed")
		return nil, err
	}
	if err := errors.Join(ctx.Err(), s.ctx.Err()); err != nil {
		return nil, errors.Join(err, listener.Close())
	}
	// The saved IP may have been missing when the runner was created.
	if index == 0 {
		index = interfaceForAddress(address)
	}
	changed := address != p.Address
	if changed {
		if err = s.save(p, address); err != nil {
			_ = listener.Close()
			s.event("address_save_failed")
			return nil, err
		}
	}
	p.Address = address
	s.rememberAdapter(p, index)
	old, invalidated := s.listener, s.invalidated
	s.listener, s.address, s.index = listener, address, index
	s.invalidated = false
	if s.advertisement != nil {
		_ = s.advertisement.Close()
	}
	s.advertisement, err = peerdiscovery.Advertise(s.ctx, address)
	if old != nil && !invalidated {
		_ = old.Close()
	}
	if err != nil || peerdiscovery.BroadcastUnavailable(s.advertisement) {
		s.event("address_advertisement_unavailable")
	} else if changed || old != nil {
		s.event("address_listener_rebound")
	} else {
		s.event("address_listener_ready")
	}
	return listener, nil
}

func (s *productListen) Close() error {
	s.cancel()
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var err error
	if s.listener != nil {
		err = s.listener.Close()
	}
	if s.advertisement != nil {
		err = errors.Join(err, s.advertisement.Close())
	}
	return err
}
