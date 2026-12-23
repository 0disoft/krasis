package transport

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/0disoft/krasis/internal/control"
)

const ALPNProtocol = "krasis/1"

const ALPNInputPreparation = "krasis/1.prepare"

const ALPNCursorHeight = "krasis/1.height"

const (
	alpnVerticalTop    = "krasis/1.vertical-top"
	alpnVerticalBottom = "krasis/1.vertical-bottom"
)

// The selected protocol names the listener's exit edge. When layout is
// vertical, advertise only that arrangement: mismatched or older peers must
// not start an input session with a different idea of the physical layout.
func EnableVerticalLayout(config *tls.Config, local control.ScreenEdge, listener bool) {
	if !listener {
		local = local.Opposite()
	}
	switch local {
	case control.ScreenEdgeTop:
		config.NextProtos = []string{alpnVerticalTop}
	case control.ScreenEdgeBottom:
		config.NextProtos = []string{alpnVerticalBottom}
	}
}

const overlapALPN = "krasis/1.overlap/"

// Both ends must offer the identical listener-oriented profile. No legacy
// protocol is offered while a partial edge is selected.
func EnableEdgeOverlap(config *tls.Config, edge control.ScreenEdge, overlap control.EdgeOverlap, listener bool) error {
	if !listener {
		edge, overlap = edge.Opposite(), overlap.Reversed()
	}
	profile := overlap.Profile(edge)
	if profile == "" {
		return control.ErrInvalidBoundaryConfig
	}
	config.NextProtos = []string{overlapALPN + profile}
	return nil
}

func peerLayout(protocol string) (control.ScreenEdge, control.EdgeOverlap) {
	if raw, ok := strings.CutPrefix(protocol, overlapALPN); ok {
		edge, profile, err := control.ParseEdgeProfile(raw)
		if err == nil {
			return edge, profile
		}
	}
	return verticalListenerEdge(protocol), control.EdgeOverlap{}
}

func verticalListenerEdge(protocol string) control.ScreenEdge {
	switch protocol {
	case alpnVerticalTop:
		return control.ScreenEdgeTop
	case alpnVerticalBottom:
		return control.ScreenEdgeBottom
	}
	return ""
}

func validPeerProtocol(protocol string) bool {
	protocol = strings.TrimPrefix(protocol, pressurePrefix)
	edge, _ := peerLayout(protocol)
	return protocol == ALPNProtocol || protocol == ALPNInputPreparation || protocol == ALPNCursorHeight || edge.Valid()
}

func EnableCursorHeight(config *tls.Config) {
	config.NextProtos = []string{ALPNCursorHeight, ALPNInputPreparation, ALPNProtocol}
}

// Opt in only at a product endpoint that installs the preparation handler.
// Both directions retain the legacy ALPN for mixed-generation connections.
func EnableInputPreparation(config *tls.Config) {
	config.NextProtos = []string{ALPNInputPreparation, ALPNProtocol}
}

type AuthenticatedPeerRole string

const (
	AuthenticatedPeerListener  AuthenticatedPeerRole = "LISTENER"
	AuthenticatedPeerConnector AuthenticatedPeerRole = "CONNECTOR"
)

type AuthenticatedPeerContext struct {
	CertificateSHA256 string
	Role              AuthenticatedPeerRole
}

func (peer AuthenticatedPeerContext) Validate() error {
	if len(peer.CertificateSHA256) != sha256.Size*2 {
		return errors.New("authenticated peer certificate fingerprint is invalid")
	}
	if _, err := hex.DecodeString(peer.CertificateSHA256); err != nil {
		return errors.New("authenticated peer certificate fingerprint is invalid")
	}
	if peer.Role != AuthenticatedPeerListener && peer.Role != AuthenticatedPeerConnector {
		return errors.New("authenticated peer role is invalid")
	}
	return nil
}

var (
	ErrInvalidTLSConfig   = errors.New("invalid peer TLS configuration")
	ErrPeerAuthentication = errors.New("peer TLS authentication failed")
)

func NewServerTLSConfig(identity tls.Certificate, clientRoots *x509.CertPool) (*tls.Config, error) {
	if err := validateIdentity(identity); err != nil {
		return nil, err
	}
	if clientRoots == nil {
		return nil, errors.Join(ErrInvalidTLSConfig, errors.New("client trust roots are required"))
	}
	return &tls.Config{
		Certificates: []tls.Certificate{identity},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    clientRoots.Clone(),
		MinVersion:   tls.VersionTLS13,
		MaxVersion:   tls.VersionTLS13,
		NextProtos:   []string{ALPNProtocol},
	}, nil
}

func NewClientTLSConfig(
	identity tls.Certificate,
	serverRoots *x509.CertPool,
	expectedServerName string,
) (*tls.Config, error) {
	if err := validateIdentity(identity); err != nil {
		return nil, err
	}
	if serverRoots == nil {
		return nil, errors.Join(ErrInvalidTLSConfig, errors.New("server trust roots are required"))
	}
	if expectedServerName == "" {
		return nil, errors.Join(ErrInvalidTLSConfig, errors.New("expected server name is required"))
	}
	return &tls.Config{
		Certificates: []tls.Certificate{identity},
		RootCAs:      serverRoots.Clone(),
		ServerName:   expectedServerName,
		MinVersion:   tls.VersionTLS13,
		MaxVersion:   tls.VersionTLS13,
		NextProtos:   []string{ALPNProtocol},
	}, nil
}

func AuthenticatePeer(ctx context.Context, connection *tls.Conn) error {
	_, err := AuthenticatePeerContext(ctx, connection)
	return err
}

func AuthenticatePeerContext(ctx context.Context, connection *tls.Conn) (AuthenticatedPeerContext, error) {
	return authenticateProtocol(ctx, connection, validPeerProtocol)
}
func authenticateProtocol(ctx context.Context, connection *tls.Conn, accept func(string) bool) (AuthenticatedPeerContext, error) {
	if ctx == nil || connection == nil {
		return AuthenticatedPeerContext{}, errors.Join(ErrPeerAuthentication, errors.New("context and TLS connection are required"))
	}
	if err := connection.HandshakeContext(ctx); err != nil {
		return AuthenticatedPeerContext{}, fmt.Errorf("%w: %w", ErrPeerAuthentication, err)
	}
	state := connection.ConnectionState()
	if state.Version != tls.VersionTLS13 {
		return AuthenticatedPeerContext{}, errors.Join(ErrPeerAuthentication, ErrPeerTLSVersion)
	}
	if !accept(state.NegotiatedProtocol) {
		return AuthenticatedPeerContext{}, errors.Join(ErrPeerAuthentication, ErrPeerALPN)
	}
	if len(state.PeerCertificates) == 0 || len(state.VerifiedChains) == 0 {
		return AuthenticatedPeerContext{}, errors.Join(ErrPeerAuthentication, ErrPeerCertificateChain)
	}
	certificate := state.PeerCertificates[0]
	peer, err := AuthenticatedPeerFromCertificate(certificate)
	if err != nil {
		return AuthenticatedPeerContext{}, errors.Join(ErrPeerAuthentication, ErrPeerRole, err)
	}
	return peer, nil
}

func AuthenticatedPeerFromCertificate(certificate *x509.Certificate) (AuthenticatedPeerContext, error) {
	if certificate == nil || len(certificate.Raw) == 0 {
		return AuthenticatedPeerContext{}, errors.New("authenticated peer certificate is required")
	}
	fingerprint := sha256.Sum256(certificate.Raw)
	peer := AuthenticatedPeerContext{
		CertificateSHA256: hex.EncodeToString(fingerprint[:]),
		Role:              authenticatedPeerRole(certificate),
	}
	if err := peer.Validate(); err != nil {
		return AuthenticatedPeerContext{}, err
	}
	return peer, nil
}

func authenticatedPeerRole(certificate *x509.Certificate) AuthenticatedPeerRole {
	if certificate == nil {
		return ""
	}
	var listener, connector bool
	for _, usage := range certificate.ExtKeyUsage {
		switch usage {
		case x509.ExtKeyUsageServerAuth:
			listener = true
		case x509.ExtKeyUsageClientAuth:
			connector = true
		}
	}
	if listener == connector {
		return ""
	}
	if listener {
		return AuthenticatedPeerListener
	}
	if connector {
		return AuthenticatedPeerConnector
	}
	return ""
}

func validateIdentity(identity tls.Certificate) error {
	if len(identity.Certificate) == 0 || identity.PrivateKey == nil {
		return errors.Join(ErrInvalidTLSConfig, errors.New("certificate chain and private key are required"))
	}
	return nil
}
