package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/netobserve"
	"github.com/0disoft/krasis/internal/transport"
)

type ListenSource struct {
	authenticationObserver func(string)
	authenticationLast     map[string]time.Time
	listener               net.Listener
	tlsConfig              *tls.Config
	keyAnchors             []*x509.Certificate
	networkPolicy          ListenNetworkPolicy
	handshakeTimeout       time.Duration
	preAuthSlots           chan struct{}
	preAuthAdmission       *preAuthAdmission
	preAuthMetrics         preAuthMetricCounters
	shutdown               context.Context
	cancel                 context.CancelFunc
	roundMu                sync.Mutex
	round                  *listenRound
	acceptErr              error
	workers                sync.WaitGroup
	closeOnce              sync.Once
	closeErr               error
}

const (
	DefaultPreAuthHandshakeTimeout = 5 * time.Second
	MaxConcurrentPreAuthHandshakes = 4
)

type listenRound struct {
	ctx     context.Context
	cancel  context.CancelFunc
	ready   chan listenResult
	workers sync.WaitGroup
}

type listenResult struct {
	connection Connection
	err        error
}

// ListenAcceptError reports that the underlying Accept loop has stopped.
// A new ListenSource is needed before another connection can be accepted.
type ListenAcceptError struct{ Err error }

func (err *ListenAcceptError) Error() string { return err.Err.Error() }
func (err *ListenAcceptError) Unwrap() error { return err.Err }

func NewListenSource(address string, tlsConfig *tls.Config, anchors ...*x509.Certificate) (*ListenSource, error) {
	return NewListenSourceWithPolicy(
		address,
		tlsConfig,
		ListenNetworkTrustedPrivate,
		DefaultPreAuthAdmissionConfig(),
		anchors...,
	)
}

func NewListenSourceWithPolicy(
	address string,
	tlsConfig *tls.Config,
	networkPolicy ListenNetworkPolicy,
	admissionConfig PreAuthAdmissionConfig,
	anchors ...*x509.Certificate,
) (*ListenSource, error) {
	if address == "" || tlsConfig == nil {
		return nil, errors.New("listen address and TLS config are required")
	}
	if err := networkPolicy.validate(); err != nil {
		return nil, err
	}
	if err := admissionConfig.validate(); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	return listenOn(listener, tlsConfig, networkPolicy, admissionConfig, anchors...)
}

// NewListenSourceOn takes ownership of a reserved socket, including on failure.
func NewListenSourceOn(listener net.Listener, config *tls.Config, anchors ...*x509.Certificate) (*ListenSource, error) {
	if listener == nil {
		return nil, errors.New("listener required")
	}
	return listenOn(listener, config, ListenNetworkTrustedPrivate, DefaultPreAuthAdmissionConfig(), anchors...)
}

func listenOn(listener net.Listener, tlsConfig *tls.Config, networkPolicy ListenNetworkPolicy, admissionConfig PreAuthAdmissionConfig, anchors ...*x509.Certificate) (*ListenSource, error) {
	source, err := newListenSourceWithPolicy(
		listener,
		tlsConfig,
		DefaultPreAuthHandshakeTimeout,
		MaxConcurrentPreAuthHandshakes,
		networkPolicy,
		admissionConfig,
		anchors...,
	)
	if err != nil {
		return nil, errors.Join(err, listener.Close())
	}
	return source, nil
}

func newListenSource(listener net.Listener, tlsConfig *tls.Config, handshakeTimeout time.Duration, maxPreAuth int) (*ListenSource, error) {
	return newListenSourceWithPolicy(
		listener,
		tlsConfig,
		handshakeTimeout,
		maxPreAuth,
		ListenNetworkTrustedPrivate,
		DefaultPreAuthAdmissionConfig(),
	)
}

func newListenSourceWithPolicy(
	listener net.Listener,
	tlsConfig *tls.Config,
	handshakeTimeout time.Duration,
	maxPreAuth int,
	networkPolicy ListenNetworkPolicy,
	admissionConfig PreAuthAdmissionConfig,
	anchors ...*x509.Certificate,
) (*ListenSource, error) {
	if listener == nil || tlsConfig == nil || handshakeTimeout <= 0 || maxPreAuth <= 0 {
		return nil, errors.New("listener, TLS config, positive handshake timeout, and pre-auth limit are required")
	}
	if err := networkPolicy.validate(); err != nil {
		return nil, err
	}
	admission, err := newPreAuthAdmission(admissionConfig)
	if err != nil {
		return nil, err
	}
	anchor, err := transport.CloneProductKeyAnchor(anchors...)
	if err != nil {
		return nil, err
	}
	shutdown, cancel := context.WithCancel(context.Background())
	source := &ListenSource{
		listener:         listener,
		tlsConfig:        tlsConfig.Clone(),
		networkPolicy:    networkPolicy,
		handshakeTimeout: handshakeTimeout,
		preAuthSlots:     make(chan struct{}, maxPreAuth),
		preAuthAdmission: admission,
		shutdown:         shutdown,
		cancel:           cancel,
	}
	if anchor != nil {
		source.keyAnchors = []*x509.Certificate{anchor}
	}
	source.workers.Add(1)
	go source.acceptLoop()
	return source, nil
}

func (source *ListenSource) Address() string {
	if source == nil || source.listener == nil {
		return ""
	}
	return source.listener.Addr().String()
}

func (source *ListenSource) NetworkPolicy() ListenNetworkPolicy {
	if source == nil {
		return ""
	}
	return source.networkPolicy
}

func (source *ListenSource) PreAuthMetrics() PreAuthMetrics {
	if source == nil {
		return PreAuthMetrics{}
	}
	return source.preAuthMetrics.snapshot()
}

func (source *ListenSource) Next(ctx context.Context) (Connection, error) {
	if source == nil || source.listener == nil || source.tlsConfig == nil || source.shutdown == nil || ctx == nil {
		return nil, errors.New("listen source is not initialized")
	}
	roundCtx, cancel := context.WithCancel(source.shutdown)
	round := &listenRound{ctx: roundCtx, cancel: cancel, ready: make(chan listenResult)}
	source.roundMu.Lock()
	if source.acceptErr != nil {
		err := source.acceptErr
		source.roundMu.Unlock()
		cancel()
		return nil, err
	}
	if source.round != nil {
		source.roundMu.Unlock()
		cancel()
		return nil, errors.New("listen source already has a pending Next call")
	}
	source.round = round
	source.roundMu.Unlock()
	defer func() {
		source.roundMu.Lock()
		cancel()
		source.roundMu.Unlock()
		// No new workers can join this canceled round. Drain its admission slots
		// before another Next can install the replacement round.
		round.workers.Wait()
		source.roundMu.Lock()
		if source.round == round {
			source.round = nil
		}
		source.roundMu.Unlock()
	}()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-source.shutdown.Done():
		return nil, errors.New("listen source is closed")
	case result := <-round.ready:
		return result.connection, result.err
	}
}

func (source *ListenSource) Close() error {
	if source == nil || source.listener == nil {
		return nil
	}
	source.closeOnce.Do(func() {
		if source.cancel != nil {
			source.cancel()
		}
		source.closeErr = source.listener.Close()
	})
	source.workers.Wait()
	return source.closeErr
}

func (source *ListenSource) acceptLoop() {
	defer source.workers.Done()
	var retryDelay time.Duration
	for {
		connection, err := source.listener.Accept()
		if err != nil {
			var temporary interface{ Temporary() bool }
			if source.shutdown.Err() == nil && !errors.Is(err, net.ErrClosed) && errors.As(err, &temporary) && temporary.Temporary() {
				if retryDelay == 0 {
					retryDelay = 5 * time.Millisecond
				} else {
					retryDelay = min(retryDelay*2, time.Second)
				}
				// Keep the same listener and pending round; cancellation interrupts backoff.
				timer := time.NewTimer(retryDelay)
				select {
				case <-source.shutdown.Done():
					timer.Stop()
					return
				case <-timer.C:
					continue
				}
			}
			if source.shutdown.Err() == nil {
				failure := &ListenAcceptError{Err: err}
				source.roundMu.Lock()
				source.acceptErr = failure
				round := source.round
				source.roundMu.Unlock()
				if round != nil {
					source.deliver(round, listenResult{err: failure})
				}
			}
			return
		}
		retryDelay = 0
		source.roundMu.Lock()
		round := source.round
		if round == nil || round.ctx.Err() != nil {
			source.roundMu.Unlock()
			_ = connection.Close()
			continue
		}
		decision := source.preAuthAdmission.allow(connection.RemoteAddr(), time.Now())
		if decision != preAuthAdmitted {
			source.roundMu.Unlock()
			source.preAuthMetrics.recordDecision(decision)
			_ = connection.Close()
			continue
		}
		select {
		case source.preAuthSlots <- struct{}{}:
			source.preAuthMetrics.recordDecision(preAuthAdmitted)
			source.workers.Add(1)
			round.workers.Add(1)
			source.roundMu.Unlock()
			go source.authenticate(round, connection)
		default:
			source.roundMu.Unlock()
			source.preAuthMetrics.rejectedBusy.Add(1)
			_ = connection.Close()
		}
	}
}

func (source *ListenSource) authenticate(round *listenRound, connection net.Conn) {
	defer source.workers.Done()
	defer round.workers.Done()
	defer func() { <-source.preAuthSlots }()
	handshakeCtx, cancel := context.WithTimeout(round.ctx, source.handshakeTimeout)
	defer cancel()
	peerConnection, err := transport.NewPeerConnection(handshakeCtx, tls.Server(connection, source.tlsConfig.Clone()), source.keyAnchors...)
	if err != nil {
		source.preAuthMetrics.handshakeFailed.Add(1)
		source.observeAuthenticationFailure(err)
		_ = connection.Close()
		return
	}
	source.preAuthMetrics.authenticated.Add(1)
	if !source.deliver(round, listenResult{connection: peerConnection}) {
		// The peer was never handed to a session. Do not wait for a TLS
		// close-notify on a canceled admission round.
		_ = connection.Close()
	}
}

func (*ListenSource) deliver(round *listenRound, result listenResult) bool {
	select {
	case round.ready <- result:
		return true
	case <-round.ctx.Done():
		return false
	}
}

type DialSource struct {
	// Configure before Next. Production observers only enqueue bounded records.
	ObserveDial func(netobserve.DialAttempt)
	// TCPTimeout optionally caps TCP dialing within the total attempt budget.
	TCPTimeout time.Duration
	// TCPContext may shorten only the socket acquisition phase. Its cleanup
	// joins any fallback watcher before authentication starts.
	TCPContext  func(context.Context) (context.Context, context.CancelFunc)
	address     string
	tlsConfig   *tls.Config
	dialTimeout time.Duration
	keyAnchors  []*x509.Certificate
}

func NewDialSource(address string, tlsConfig *tls.Config, dialTimeout time.Duration, anchors ...*x509.Certificate) (*DialSource, error) {
	if address == "" || tlsConfig == nil || dialTimeout <= 0 {
		return nil, errors.New("dial address, TLS config, and positive timeout are required")
	}
	anchor, err := transport.CloneProductKeyAnchor(anchors...)
	if err != nil {
		return nil, err
	}
	source := &DialSource{address: address, tlsConfig: tlsConfig.Clone(), dialTimeout: dialTimeout}
	if anchor != nil {
		source.keyAnchors = []*x509.Certificate{anchor}
	}
	return source, nil
}

func (source *DialSource) Next(ctx context.Context) (Connection, error) {
	if source == nil || source.address == "" || source.tlsConfig == nil || source.dialTimeout <= 0 {
		return nil, errors.New("dial source is not initialized")
	}
	// TCP acceptance is not authentication. Keep both phases within one
	// attempt budget so a silent TLS peer cannot retain a socket indefinitely.
	ctx, cancel := context.WithTimeout(ctx, source.dialTimeout)
	defer cancel()
	dialer := net.Dialer{Timeout: source.dialTimeout}
	if source.TCPTimeout > 0 {
		dialer.Timeout = min(dialer.Timeout, source.TCPTimeout)
	}
	started := time.Now()
	tcp := ctx
	var release context.CancelFunc
	if source.TCPContext != nil {
		tcp, release = source.TCPContext(ctx)
	}
	connection, err := dialer.DialContext(tcp, "tcp", source.address)
	if release != nil {
		if errors.Is(err, context.Canceled) && errors.Is(context.Cause(tcp), context.DeadlineExceeded) {
			err = context.DeadlineExceeded
		}
		release()
	}
	if source.ObserveDial != nil {
		local := ""
		if connection != nil {
			local = connection.LocalAddr().String()
		}
		source.ObserveDial(netobserve.DialAttempt{Address: source.address, Local: local, Phase: "tcp", Duration: time.Since(started), Err: err})
	}
	if err != nil {
		return nil, err
	}
	started = time.Now()
	peerConnection, err := transport.NewPeerConnection(ctx, tls.Client(connection, source.tlsConfig.Clone()), source.keyAnchors...)
	if source.ObserveDial != nil {
		source.ObserveDial(netobserve.DialAttempt{Address: source.address, Local: connection.LocalAddr().String(), Phase: "tls_auth", Duration: time.Since(started), Err: err})
	}
	if err != nil {
		return nil, closeConnectionOnError(connection, err)
	}
	return peerConnection, nil
}

func (*DialSource) Close() error { return nil }

func closeConnectionOnError(connection net.Conn, cause error) error {
	if connection == nil {
		return cause
	}
	return errors.Join(cause, connection.Close())
}
