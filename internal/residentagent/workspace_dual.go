//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/netip"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

// The diagonals A-D and B-C compare reservations only. Neither channel
// becomes a PeerConnection or grants desktop or transfer permissions.
type ledgerRoute struct {
	local             string
	address           string
	listener, primary bool
	anchor            *x509.Certificate
	check             func() error
	agreement         transport.Agreement
}

func (o *Operations) ledgerRoute(q localapi.CutoverRequest, d v1.Document, listener bool) (*ledgerRoute, error) {
	a := q.Allocation
	src, dst := d.Local, d.Other()
	if !listener {
		src, dst = dst, src
	}
	if !a.Matches(*q.Group, src, dst) {
		return nil, v1.ErrDenied
	}
	primary := a.Groups[0].ID == q.Group.Group
	other := a.Groups[0]
	if primary {
		other = a.Groups[1]
	}
	want, role := other.Source, transport.AuthenticatedPeerListener
	if listener {
		want, role = other.Target, transport.AuthenticatedPeerConnector
	}
	store, ok := o.trust.(*truststore.Store)
	if !ok {
		return nil, v1.ErrDenied
	}
	_, peers, e := store.MigrationSnapshot()
	if e != nil {
		return nil, e
	}
	for _, p := range peers {
		if p.Role != role || p.RevokedAt != nil || p.Profile == nil || p.Profile.Validate() != nil {
			continue
		}
		peer := transport.AuthenticatedPeerContext{Role: role, CertificateSHA256: p.Fingerprint}
		anchor, e := store.PeerKeyAnchor(peer, time.Now())
		if e != nil {
			continue
		}
		key, e := transport.ProductKeyFingerprint(anchor)
		if e != nil || v1.SeedID("role", key) != want {
			continue
		}
		addr, e := netip.ParseAddrPort(p.Profile.Address)
		if e != nil {
			return nil, e
		}
		port := a.Port
		if primary != listener {
			port++
		}
		if port == addr.Port() || int(port) == int(addr.Port())+1 {
			return nil, v1.ErrDenied
		}
		check, e := store.NewKeyAnchorMonitor(peer, time.Now())
		if e != nil {
			return nil, e
		}
		first := a.Groups[0]
		cmd := v2.Command{Group: first.ID, Revision: first.Revision, Expected: first.Generation - 1, ID: q.Group.ID}
		return &ledgerRoute{
			local: d.Local, address: netip.AddrPortFrom(addr.Addr(), port).String(),
			listener: listener, primary: primary, anchor: anchor,
			check:     func() error { return check(time.Now(), nil) },
			agreement: transport.Agreement{Command: cmd, Pair: first.ID, Digest: a.Digest(), Intent: "multi-group", Phase: "reserved"},
		}, nil
	}
	return nil, v1.ErrDenied
}

type ledgerLink struct {
	net.Conn
	channel transport.WorkspaceChannel
}

func (s *nativePairSource) joinLedger(ctx context.Context) (*ledgerLink, error) {
	r := s.route
	raw, e := cutoverSocket(ctx, r.address, r.listener)
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			raw.Close()
		}
	}()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	if e = raw.SetDeadline(time.Now().Add(4 * time.Second)); e != nil {
		return nil, e
	}
	role := transport.AuthenticatedPeerConnector
	if r.listener {
		role = transport.AuthenticatedPeerListener
	}
	if e = s.o.workspaceIdentity.LockContext(ctx); e != nil {
		return nil, e
	}
	cert, e := s.o.credentials.OpenTransport(role, time.Now())
	s.o.workspaceIdentity.Unlock()
	if e != nil {
		return nil, e
	}
	key, e := transport.ProductKeyFingerprint(cert.Leaf)
	if e != nil || v1.SeedID("role", key) != r.local {
		return nil, v1.ErrDenied
	}
	ch, e := transport.OpenPinnedWorkspaceV3(ctx, raw, func() (tls.Certificate, error) { return cert, nil }, r.anchor, r.listener, r.check)
	if e != nil {
		return nil, e
	}
	if !s.validReservation() {
		return nil, v1.ErrStale
	}
	if e = ch.AgreeV3(r.agreement, r.listener); e != nil {
		return nil, e
	}
	ok = true
	return &ledgerLink{raw, ch}, nil
}
func (s *nativePairSource) validReservation() bool {
	state, e := appsettings.ReadPairState(s.o.localAppData)
	return e == nil && state.Outstanding && state.Modern() && state.Transition.Command == *s.q.Group && state.Transition.AllocationDigest == s.route.agreement.Digest
}

// Loss of the comparison channel cannot transfer ownership. Keep the
// immutable local reservation, but stop both pairs on explicit disagreement.
func (s *nativePairSource) watchAllocation(ctx context.Context, cancel context.CancelCauseFunc) {
	link := s.link
	var ready chan *ledgerLink
	if s.route.primary {
		// Continue checking the first pair while the other two users are absent.
		ready = make(chan *ledgerLink, 1)
		go func() { l, _ := s.joinLedger(ctx); ready <- l }()
	}
	defer func() {
		if ready != nil {
			link = <-ready
		}
		if link != nil {
			link.Close()
		}
	}()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case link = <-ready:
			ready = nil
			continue
		case <-tick.C:
		}
		valid := s.validReservation()
		if link != nil {
			a := s.route.agreement
			a.Phase = "active"
			e := link.SetDeadline(time.Now().Add(2 * time.Second))
			if !valid {
				a.Phase = "invalid"
			}
			if e == nil {
				// An invalid participant always speaks first, even on the
				// normally read-first side, so both endpoints see the mismatch.
				e = link.channel.AgreeV3(a, s.route.listener || !valid)
			}
			// AgreeV3 returns the sentinel directly for a mismatched decision.
			// Transport read errors can also wrap it, including a peer reset.
			if e == transport.ErrInvalidFrame {
				valid = false
			}
			if e != nil {
				link.Close()
				link = nil
			}
		}
		if !valid {
			cancel(v1.ErrStale)
			return
		}
	}
}
