package productidentity

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/transport"
)

func TestWorkspaceV1ProductPin(t *testing.T) {
	get := func(role transport.AuthenticatedPeerRole) tls.Certificate {
		s := testStore(t)
		at := time.Now().Add(-60 * 24 * time.Hour)
		if _, _, err := s.OpenOrCreate(at); err != nil {
			t.Fatal(err)
		}
		anchor, err := s.OpenTransport(role, at)
		if err != nil {
			t.Fatal(err)
		}
		return anchor
	}
	server := get(transport.AuthenticatedPeerListener)
	client := get(transport.AuthenticatedPeerConnector)
	allow := func() error { return nil }
	renewal := func(anchor tls.Certificate) func() (tls.Certificate, error) {
		return func() (tls.Certificate, error) { return RenewableTransport(anchor, time.Now()) }
	}
	for _, other := range []tls.Certificate{client, get(transport.AuthenticatedPeerConnector)} {
		a, b := net.Pipe()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		done := make(chan error, 1)
		go func() {
			defer a.Close()
			rx, err := transport.OpenPinnedWorkspace(ctx, a, renewal(server), client.Leaf, true, allow)
			if err == nil {
				expected, _ := transport.AuthenticatedPeerFromCertificate(client.Leaf)
				if rx.Peer != expected {
					err = transport.ErrPeerAuthentication
				}
			}
			done <- err
		}()
		tx, err := transport.OpenPinnedWorkspace(ctx, b, renewal(other), server.Leaf, false, allow)
		if err != nil {
			b.Close()
		}
		se := <-done
		b.Close()
		cancel()
		if other.Leaf != client.Leaf {
			if se == nil {
				t.Fatal("unpaired anchor accepted")
			}
			continue
		}
		expected, _ := transport.AuthenticatedPeerFromCertificate(server.Leaf)
		if err != nil || se != nil || tx.Peer != expected {
			t.Fatal(err, se)
		}
	}
}
