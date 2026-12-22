package residentagent

import (
	"context"
	"crypto/tls"
	"errors"
	"net/netip"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/netobserve"
	"github.com/0disoft/krasis/internal/peerdiscovery"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
)

func productNetworkSource(ctx context.Context, alias string, prepared productConnection, sessionTLS *tls.Config, trust *truststore.Store, log *productlog.Logger, observer agent.SupervisorObserver, dialMonitor *netobserve.DialMonitor, network *netobserve.Monitor) (agent.ConnectionSource, error) {
	load := func() (truststore.ConnectionProfile, error) {
		profile, err := trust.Connection(alias)
		switch {
		case errors.Is(err, truststore.ErrPeerRevoked):
			return profile, errors.Join(agent.ErrSessionTrustRevoked, err)
		case errors.Is(err, truststore.ErrPeerNotFound), errors.Is(err, truststore.ErrStoreNotFound), err == nil && profile.Fingerprint != prepared.peer.CertificateSHA256:
			return profile, errors.Join(agent.ErrSessionTrustMissing, err)
		}
		return profile, err
	}
	if prepared.peer.Role == transport.AuthenticatedPeerConnector {
		return newProductListen(ctx, prepared.profile, sessionTLS, load, func(p truststore.ConnectionProfile, address string) error {
			_, err := trust.SetConnectionAddress(alias, p.Fingerprint, p.Address, address)
			return err
		}, func(code string) {
			log.Event(code)
			if session, ok := observer.(*sessionObserver); ok {
				session.observeListener(code)
			}
		}, func(p truststore.ConnectionProfile, save *[32]byte) ([32]byte, error) {
			return trust.ListenerHint(alias, p, save)
		}, network.PathChanges(), prepared.anchor)
	}
	var route func() (string, func(string))
	var hint func(context.Context, string) []string
	if session, ok := observer.(*sessionObserver); ok && session.operations != nil && session.operations.localAppData != "" {
		base := session.operations.localAppData
		route = func() (string, func(string)) {
			site, prefix := netobserve.PrivateSite()
			if site == "" {
				return "", nil
			}
			preferred, save := appsettings.WorkspaceRoute(base, prepared.peer.CertificateSHA256, site)
			if save == nil {
				return "", nil
			}
			onLAN := func(address string) bool {
				ap, err := netip.ParseAddrPort(address)
				return err == nil && ap.Addr().IsPrivate() && prefix.Contains(ap.Addr())
			}
			if !onLAN(preferred) {
				preferred = ""
			}
			return preferred, func(address string) {
				if onLAN(address) {
					if current, _ := netobserve.PrivateSite(); current == site {
						save(address)
					}
				}
			}
		}
		hint = func(ctx context.Context, address string) []string {
			host, err := appsettings.RecoveryHost(base, prepared.peer.CertificateSHA256)
			if err != nil || host == "" {
				return nil
			}
			return peerdiscovery.ResolveLocal(ctx, host, address)
		}
	}
	return &boundedProductDial{
		route:        route,
		hint:         hint,
		observeDial:  dialMonitor.Observe,
		pathRevision: network.PathRevision,
		load:         load,
		fingerprint:  prepared.peer.CertificateSHA256,
		tlsConfig:    sessionTLS,
		anchor:       prepared.anchor,
		discover:     peerdiscovery.Discover,
		save: func(p truststore.ConnectionProfile, address string) error {
			_, err := trust.SetConnectionAddress(alias, p.Fingerprint, p.Address, address)
			return err
		},
		observe: func(code string) {
			log.Event(code)
			if session, ok := observer.(*sessionObserver); ok {
				session.observeListener(code)
			}
		},
	}, nil
}
