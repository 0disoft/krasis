package residentagent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/transport"
)

func TestProductDialPrefetchOverlapsOnlyCollection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newProductDialFixture()
		f.options.now = time.Now
		start := time.Now()
		var began time.Duration
		f.source.discover = func(context.Context) ([]string, error) {
			began = time.Since(start)
			time.Sleep(1500 * time.Millisecond)
			return []string{"127.0.0.2:4242"}, nil
		}
		f.at = func(stage string, _ context.Context) {
			if stage == "primary" {
				time.Sleep(3 * time.Second)
			}
			if stage == "candidate" && time.Since(start) != 3*time.Second {
				t.Fatal("unexpected TLS start", time.Since(start))
			}
		}
		conn, err := f.source.next(t.Context(), f.options)
		if err != nil || conn != f.connection || began != 500*time.Millisecond || f.saves != 1 || f.dials != 2 {
			t.Fatal(err, began, f.saves, f.dials)
		}
	})
}

func TestProductDialPrimarySuccessRetiresLookup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newProductDialFixture()
		f.options.now = time.Now
		joined := false
		f.source.discover = func(ctx context.Context) ([]string, error) {
			<-ctx.Done()
			joined = true
			return nil, ctx.Err()
		}
		f.options.dial = func(context.Context, string, time.Duration) (agent.Connection, error) {
			time.Sleep(time.Second)
			return f.connection, nil
		}
		conn, err := f.source.next(t.Context(), f.options)
		if err != nil || !joined || conn != f.connection || f.saves != 0 {
			t.Fatal(err, joined, f.saves)
		}
	})
}

func TestProductDialChangedPathRefreshesOnce(t *testing.T) {
	f := newProductDialFixture()
	revision := uint64(0)
	f.source.pathRevision = func() uint64 { return revision }
	f.source.lastDiscovery = f.now
	f.source.discover = func(context.Context) ([]string, error) { f.discovers++; return nil, nil }
	for _, want := range []int{0, 1, 1} {
		if want == 1 {
			revision = 1
		}
		if _, err := f.source.next(t.Context(), f.options); err == nil || f.discovers != want {
			t.Fatal(err, f.discovers, want)
		}
	}
}

func TestProductDialHistoricalAddressRequiresSameIdentity(t *testing.T) {
	f := newProductDialFixture()
	f.source.remember("127.0.0.3:4242")
	f.source.discover = func(context.Context) ([]string, error) { return nil, errors.New("unavailable") }
	f.connection.authenticate = func() (transport.AuthenticatedPeerContext, error) {
		return transport.AuthenticatedPeerContext{Role: transport.AuthenticatedPeerListener, CertificateSHA256: "other"}, nil
	}
	conn, err := f.source.next(t.Context(), f.options)
	if conn != nil || err == nil || f.dials != 2 || f.saves != 0 || f.connection.closes != 1 {
		t.Fatal(conn, err, f.dials, f.saves, f.connection.closes)
	}
}

func TestProductDialReplacesStalePrefetchOnPathChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newProductDialFixture()
		f.options.now = time.Now
		var revision atomic.Uint64
		f.source.pathRevision = revision.Load
		f.source.discover = func(context.Context) ([]string, error) {
			f.discovers++
			if revision.Load() == 0 {
				return []string{"127.0.0.3:4242"}, nil
			}
			return []string{"127.0.0.2:4242"}, nil
		}
		f.options.dial = func(_ context.Context, address string, _ time.Duration) (agent.Connection, error) {
			switch address {
			case "127.0.0.1:4242":
				time.Sleep(time.Second)
				revision.Add(1)
				return nil, errors.New("old route")
			case "127.0.0.2:4242":
				return f.connection, nil
			default:
				t.Fatalf("dialed stale candidate %s", address)
				return nil, nil
			}
		}
		conn, err := f.source.next(t.Context(), f.options)
		if err != nil || conn != f.connection || f.discovers != 2 || f.saves != 1 {
			t.Fatal(err, f.discovers, f.saves)
		}
	})
}
