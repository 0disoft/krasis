package netobserve

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/transport"
)

// Simulated OS observations, real retry waits and mutually authenticated
// loopback sockets. A new transport must be closed before the next outage.
func TestRecoveryTargetLoopback(t *testing.T) {
	root := filepath.Join(t.TempDir(), "credentials")
	if _, err := peercredentials.Generate(root, "127.0.0.1", time.Now()); err != nil {
		t.Fatal(err)
	}
	load := func(role string) (tls.Certificate, *x509.CertPool) {
		dir := filepath.Join(root, role)
		cert, pool, err := peercredentials.Load(filepath.Join(dir, "ca.pem"), filepath.Join(dir, "identity.pem"), filepath.Join(dir, "identity-key.pem"))
		if err != nil {
			t.Fatal(err)
		}
		return cert, pool
	}
	server, err := transport.NewServerTLSConfig(load("listener"))
	if err != nil {
		t.Fatal(err)
	}
	cert, roots := load("connector")
	client, err := transport.NewClientTLSConfig(cert, roots, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	for _, tc := range []struct {
		name   string
		budget time.Duration
	}{
		{"link", 2 * time.Second}, {"resume", 2 * time.Second}, {"peer", 2 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMonitor(t.Context(), nil)
			defer m.cancel()
			var samples []time.Duration
			for i := range 200 {
				online := make(chan struct{}, 1)
				if tc.name == "link" {
					m.observe(Snapshot{Link: LinkDown}, time.Now())
				} else {
					m.observe(Snapshot{Link: LinkUsable}, time.Now())
				}
				start := time.Now()
				switch tc.name {
				case "peer":
					online <- struct{}{}
				case "resume":
					m.observePath(Snapshot{Link: LinkUsable}, time.Now(), true)
				default:
					m.observe(Snapshot{Link: LinkUsable}, time.Now())
				}
				ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
				if err := m.WaitForPeer(ctx, 30*time.Second, online); err != nil {
					cancel()
					t.Fatalf("wake %d: %v", i, err)
				}
				err := authenticateLoopback(ctx, listener, server, client)
				cancel()
				if err != nil {
					t.Fatalf("TLS %d: %v", i, err)
				}
				samples = append(samples, time.Since(start))
			}
			slices.Sort(samples)
			p95 := samples[(95*len(samples)+99)/100-1]
			t.Logf("ready signal to mutual TLS: %d/200 p95=%s max=%s", len(samples), p95, samples[len(samples)-1])
			if p95 > tc.budget {
				t.Fatalf("p95 exceeds %s", tc.budget)
			}
		})
	}
}

func authenticateLoopback(ctx context.Context, l net.Listener, server, client *tls.Config) error {
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp4", l.Addr().String())
	if err != nil {
		return err
	}
	defer raw.Close()
	remote, err := l.Accept()
	if err != nil {
		return err
	}
	defer remote.Close()
	done := make(chan error, 1)
	go func() {
		_, err := transport.NewPeerConnection(ctx, tls.Server(remote, server))
		if err != nil {
			_ = remote.Close()
		}
		done <- err
	}()
	_, err = transport.NewPeerConnection(ctx, tls.Client(raw, client))
	if err != nil {
		_ = raw.Close()
	}
	other := <-done
	if err != nil {
		return err
	}
	return other
}

func TestRecoveryTargetLongOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var link atomic.Uint32
		link.Store(uint32(LinkDown))
		m := start(t.Context(), func(context.Context) Snapshot { return Snapshot{Link: Link(link.Load())} }, nil)
		defer m.Close()
		synctest.Wait()
		for range 120 {
			if err := m.Wait(t.Context(), 30*time.Second); err != nil {
				t.Fatal(err)
			}
		}
		synctest.Wait()
		if !m.LinkDown() {
			t.Fatal("offline hour misreported")
		}
		link.Store(uint32(LinkUsable))
		start := time.Now()
		if err := m.Wait(t.Context(), 30*time.Second); err != nil || m.LinkDown() || time.Since(start) > 2*time.Second {
			t.Fatal("missed fallback poll", err, time.Since(start))
		}
		t.Logf("virtual offline=1h polling wake=%s", time.Since(start))
	})
}
