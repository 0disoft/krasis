package residentagent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/netobserve"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
)

const (
	savedAddressTCPTimeout = 5 * time.Second
	savedAddressTimeout    = 7 * time.Second
)

type boundedProductDial struct {
	route           func() (string, func(string))
	observeDial     func(netobserve.DialAttempt)
	load            func() (truststore.ConnectionProfile, error)
	save            func(truststore.ConnectionProfile, string) error
	discover        func(context.Context) ([]string, error)
	observe         func(string)
	hint            func(context.Context, string) []string
	lastDiscovery   time.Time
	pathRevision    func() uint64
	lastPath        uint64
	lastTCPPath     uint64
	timedOutAddress string
	timedOutPath    uint64
	recent          [2]string
	recentPath      uint64
	preferRecent    bool
	fingerprint     string
	tlsConfig       *tls.Config
	anchor          *x509.Certificate
}

func (source *boundedProductDial) event(code string) {
	if source.observe != nil {
		source.observe(code)
	}
}

func (source *boundedProductDial) Next(ctx context.Context) (agent.Connection, error) {
	return source.next(ctx)
}

// Existing profile/discovery I/O is injected on source. These optional seams
// cover the clock, authenticated transport I/O and an additional abort signal.
// Next retains the ConnectionSource interface and uses production defaults.
type productDialOptions struct {
	now     func() time.Time
	dial    func(context.Context, string, time.Duration) (agent.Connection, error)
	signal  context.Context
	connect func(context.Context, *agent.DialSource, string) (agent.Connection, error)
}

func (source *boundedProductDial) next(ctx context.Context, options ...productDialOptions) (agent.Connection, error) {
	if ctx == nil {
		return nil, errors.New("connection context is required")
	}
	opt := productDialOptions{now: time.Now}
	if len(options) > 0 {
		if options[0].now != nil {
			opt.now = options[0].now
		}
		if options[0].dial != nil {
			opt.dial = options[0].dial
		}
		opt.signal = options[0].signal
		opt.connect = options[0].connect
	}
	bounded, cancel := context.WithDeadline(ctx, opt.now().Add(12*time.Second))
	defer cancel()
	if opt.signal != nil {
		stop := context.AfterFunc(opt.signal, cancel)
		defer stop()
	}
	check := func(run context.Context) error {
		if err := run.Err(); err != nil {
			return err
		}
		if opt.signal != nil && opt.signal.Err() != nil {
			return context.Canceled
		}
		// Timer delivery may lag behind native I/O completion or scheduling.
		if deadline, ok := run.Deadline(); ok && !opt.now().Before(deadline) {
			return context.DeadlineExceeded
		}
		return nil
	}
	if err := check(bounded); err != nil {
		return nil, err
	}
	profile, err := source.load()
	if stopped := check(bounded); stopped != nil {
		return nil, stopped
	}
	if err != nil {
		return nil, err
	}
	if profile.Fingerprint != source.fingerprint {
		return nil, errors.New("connection profile peer changed during reconnect")
	}
	initialPath := source.path()
	var preferred string
	var record func(string)
	if source.route != nil && source.save != nil {
		preferred, record = source.route()
	}
	finish := func(connection agent.Connection, address string, verified bool) (agent.Connection, error) {
		if record != nil && source.path() == initialPath {
			if !verified {
				actual, err := connection.AuthenticatedPeer()
				verified = err == nil && actual.CertificateSHA256 == source.fingerprint && actual.Role == transport.AuthenticatedPeerListener
			}
			if verified && source.path() == initialPath && check(bounded) == nil {
				record(address)
			}
		}
		if stopped := check(bounded); stopped != nil {
			return nil, errors.Join(stopped, connection.Close())
		}
		source.timedOutAddress = ""
		source.remember(address)
		source.recentPath, source.preferRecent = initialPath, source.path() == initialPath
		return connection, nil
	}
	_, port, _ := net.SplitHostPort(profile.Address)
	seen := map[string]bool{}
	eligible := func(address string) bool {
		settings := profile.ConnectionSettings
		settings.Address = address
		_, candidatePort, _ := net.SplitHostPort(address)
		return address != "" && !seen[address] && address != profile.Address && candidatePort == port && settings.Validate() == nil
	}
	var lookup *addressLookup
	repeat := source.timedOutAddress == profile.Address && source.timedOutPath == initialPath
	source.timedOutAddress = ""
	identityFailed := false
	if opt.dial == nil {
		opt.dial = func(ctx context.Context, address string, timeout time.Duration) (agent.Connection, error) {
			d, err := source.addressDialer(address, timeout)
			if err != nil {
				return nil, err
			}
			primary := address == profile.Address
			if primary && repeat && lookup != nil && lookup.path == initialPath && d.TCPTimeout == savedAddressTCPTimeout {
				d.TCPContext = lookup.fallbackContext(source.path, eligible)
			}
			d.ObserveDial = func(a netobserve.DialAttempt) {
				if source.observeDial != nil {
					source.observeDial(a)
				}
				if a.Phase == "tcp" && a.Err == nil {
					source.event("address_authenticating")
				}
				if a.Phase == "tls_auth" && a.Err != nil {
					identityFailed = true
					source.event("address_auth_failed")
				}
				var timeoutErr net.Error
				if primary && a.Phase == "tcp" && a.Duration >= savedAddressTCPTimeout && errors.As(a.Err, &timeoutErr) && timeoutErr.Timeout() && ctx.Err() == nil && source.path() == initialPath {
					source.timedOutAddress, source.timedOutPath = address, initialPath
				}
			}
			if opt.connect != nil {
				return opt.connect(ctx, d, address)
			}
			return d.Next(ctx)
		}
	}
	dial := func(address string, timeout time.Duration) (agent.Connection, error) {
		if err := check(bounded); err != nil {
			return nil, err
		}
		attempt, stop := context.WithDeadline(bounded, opt.now().Add(timeout))
		defer stop()
		connection, err := opt.dial(attempt, address, timeout)
		if stopped := check(attempt); stopped != nil {
			err = stopped
		}
		if err != nil && connection != nil {
			err = errors.Join(err, connection.Close())
			connection = nil
		}
		if err == nil && connection == nil {
			err = errors.New("dial returned no connection")
		}
		return connection, err
	}
	candidate := func(address string) (agent.Connection, error) {
		if !eligible(address) {
			return nil, nil
		}
		seen[address] = true
		connection, err := dial(address, time.Second)
		if err != nil {
			if stopped := check(bounded); stopped != nil {
				return nil, errors.Join(stopped, err)
			}
			source.event("address_candidate_rejected")
			return nil, nil
		}
		actual, err := connection.AuthenticatedPeer()
		if stopped := check(bounded); stopped != nil {
			return nil, errors.Join(stopped, connection.Close())
		}
		if err != nil || actual.CertificateSHA256 != source.fingerprint || actual.Role != transport.AuthenticatedPeerListener {
			identityFailed = true
			_ = connection.Close()
			source.event("address_candidate_rejected")
			return nil, nil
		}
		// Recheck the alias binding after TLS. Saving also compares identity/address
		// under the trust-store lock, preserving concurrent layout edits.
		current, err := source.load()
		if stopped := check(bounded); stopped != nil {
			return nil, errors.Join(stopped, connection.Close())
		}
		if err != nil || current.Fingerprint != profile.Fingerprint || current.Address != profile.Address {
			_ = connection.Close()
			return nil, errors.New("connection profile changed during discovery")
		}
		err = source.save(profile, address)
		if stopped := check(bounded); stopped != nil {
			return nil, errors.Join(stopped, connection.Close())
		}
		if err != nil {
			_ = connection.Close()
			source.event("address_save_failed")
			return nil, err
		}
		source.event("address_discovery_confirmed")
		if stopped := check(bounded); stopped != nil {
			return nil, errors.Join(stopped, connection.Close())
		}
		return finish(connection, address, true)
	}
	// A saved workspace hint may lag a successful authenticated migration.
	// Give the last working primary one head start on the same network only.
	recentFirst := source.preferRecent && source.recentPath == initialPath && source.recent[0] == profile.Address
	source.preferRecent = false
	if !recentFirst && preferred != "" && source.path() == initialPath {
		if conn, err := candidate(preferred); conn != nil || err != nil {
			return conn, err
		}
	}
	if err := check(bounded); err != nil {
		return nil, err
	}
	// Start only routing lookups on a slow primary. The caller remains the
	// sole owner of TLS, connection disposal and trust-store mutations.
	if source.discover != nil && source.save != nil {
		lookup = source.prefetch(bounded, profile.Address, opt.now)
		if lookup != nil && repeat {
			source.event("address_discovery_started")
		}
	}
	connection, original := dial(profile.Address, savedAddressTimeout)
	if lookup != nil {
		lookup.finish(original == nil || bounded.Err() != nil || lookup.path != source.path())
	}
	if stopped := check(bounded); stopped != nil {
		if connection != nil {
			stopped = errors.Join(stopped, connection.Close())
		}
		return nil, errors.Join(stopped, original)
	}
	if original == nil {
		return finish(connection, profile.Address, false)
	}
	if recentFirst && preferred != "" && source.path() == initialPath {
		if conn, err := candidate(preferred); conn != nil || err != nil {
			return conn, err
		}
	}
	if source.discover == nil || source.save == nil {
		return nil, original
	}
	path := source.path()
	prefetched := lookup != nil && lookup.started && lookup.path == path
	if !prefetched {
		if !source.canDiscover(opt.now(), path) {
			return nil, original
		}
		lookup = &addressLookup{at: opt.now()}
	}
	source.lastDiscovery, source.lastPath = lookup.at, path
	source.event("address_discovery_started")
	if err := check(bounded); err != nil {
		return nil, err
	}
	if !prefetched {
		lookup.addresses, lookup.err = source.recoveryCandidates(bounded, profile.Address)
	}
	if stopped := check(bounded); stopped != nil {
		return nil, stopped
	}
	if lookup.err != nil {
		source.event("address_discovery_unavailable")
		lookup.addresses = nil
	}
	// Prefer fresh routing hints over historical addresses on a busy LAN.
	candidates := append(lookup.addresses, source.recent[:]...)
	for _, address := range candidates {
		if err := check(bounded); err != nil {
			return nil, err
		}
		if len(seen) >= 8 {
			break
		}
		if conn, err := candidate(address); conn != nil || err != nil {
			return conn, err
		}
	}
	if identityFailed {
		source.event("address_auth_failed")
	} else if lookup.err == nil || len(seen) != 0 {
		source.event("address_discovery_exhausted")
	}
	if stopped := check(bounded); stopped != nil {
		return nil, stopped
	}
	return nil, original
}

func (source *boundedProductDial) addressDialer(address string, timeout time.Duration) (*agent.DialSource, error) {
	var anchors []*x509.Certificate
	if source.anchor != nil {
		anchors = []*x509.Certificate{source.anchor}
	}
	d, err := agent.NewDialSource(address, source.tlsConfig, timeout, anchors...)
	if err != nil {
		return nil, err
	}
	if timeout == savedAddressTimeout {
		d.TCPTimeout = source.primaryTCPTimeout()
	}
	return d, nil
}

func (*boundedProductDial) Close() error { return nil }

// Only candidate collection overlaps. TLS, identity checks and persistence
// stay serial and the lookup is joined before returning to the caller.
func (source *boundedProductDial) recoveryCandidates(ctx context.Context, address string) ([]string, error) {
	if source.hint == nil {
		return source.discover(ctx)
	}
	names := make(chan []string, 1)
	lookup, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	go func() {
		hosts := source.hint(lookup, address)
		if lookup.Err() != nil {
			hosts = nil
		}
		names <- hosts
	}()
	candidates, err := source.discover(ctx)
	hosts := <-names
	if len(hosts) == 0 {
		return candidates, err
	}
	if err != nil {
		return hosts, nil
	}
	return append(hosts, candidates...), nil
}
