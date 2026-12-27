package residentagent

import (
	"context"
	"crypto/tls"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/netobserve"
	"github.com/0disoft/krasis/internal/transport"
)

const savedTestAddress = "127.0.0.1:4242"

// Let the production watcher interrupt only a pending TCP connect. Simulate
// a successful handshake by spending the rest of the time on the parent.
func repeatDialFixture(t *testing.T, tcp, handshake time.Duration) *productDialFixture {
	f := newProductDialFixture()
	f.source.tlsConfig = &tls.Config{}
	f.options = productDialOptions{now: time.Now, connect: func(ctx context.Context, d *agent.DialSource, addr string) (agent.Connection, error) {
		f.dials++
		if addr != savedTestAddress {
			time.Sleep(100 * time.Millisecond)
			return f.connection, ctx.Err()
		}
		start := time.Now()
		run := ctx
		if d.TCPContext != nil {
			var release context.CancelFunc
			run, release = d.TCPContext(ctx)
			defer release()
		}
		var err error
		select {
		case <-run.Done():
			err = context.Cause(run)
		case <-time.After(min(tcp, d.TCPTimeout)):
			if tcp >= d.TCPTimeout {
				err = context.DeadlineExceeded
			}
		}
		d.ObserveDial(netobserve.DialAttempt{Phase: "tcp", Address: addr, Duration: time.Since(start), Err: err})
		if err != nil {
			return nil, err
		}
		time.Sleep(handshake)
		return f.connection, ctx.Err()
	}}
	return f
}

func TestSamePathRepeatRecoveryP95(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var before, after []time.Duration
		for i := range 100 {
			for _, useHistory := range []bool{false, true} {
				f := repeatDialFixture(t, 10*time.Second, 0)
				f.source.discover = func(context.Context) ([]string, error) { return nil, nil }
				start := time.Now()
				if c, err := f.source.next(t.Context(), f.options); c != nil || !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 5*time.Second {
					t.Fatal("first timeout", c, err, time.Since(start))
				}
				if f.source.timedOutAddress != savedTestAddress {
					t.Fatal("missing timeout")
				}
				if !useHistory {
					f.source.timedOutAddress = ""
				}
				time.Sleep(11 * time.Second) // Keep the 15 s discovery cooldown.
				f.source.discover = func(context.Context) ([]string, error) {
					time.Sleep(time.Duration(1401+i) * time.Millisecond)
					return []string{"127.0.0.2:4242"}, nil
				}
				start = time.Now()
				c, err := f.source.next(t.Context(), f.options)
				if err != nil || c != f.connection || f.saves != 1 || f.dials != 3 || f.source.timedOutAddress != "" {
					t.Fatal(c, err, f.saves, f.dials)
				}
				if useHistory {
					after = append(after, time.Since(start))
				} else {
					before = append(before, time.Since(start))
				}
				c.Close()
			}
		}
		slices.Sort(before)
		slices.Sort(after)
		t.Logf("same path, virtual repeat only: n=100 each, p95 %s -> %s", before[94], after[94])
		if before[94] != 5100*time.Millisecond || after[94] != 2095*time.Millisecond || after[94]*10 > before[94]*7 {
			t.Fatal(before[94], after[94])
		}
	})
}

func TestSamePathFallbackGuards(t *testing.T) {
	for _, mode := range []string{"empty", "invalid", "cooldown", "slow-tls", "cancel", "wrong-peer", "different-path", "different-address", "no-history"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				delay := 4 * time.Second
				if mode == "slow-tls" {
					delay = time.Second
				}
				f := repeatDialFixture(t, delay, 2*time.Second)
				f.source.timedOutAddress = savedTestAddress
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				switch mode {
				case "empty":
					f.source.discover = func(context.Context) ([]string, error) { return nil, nil }
				case "invalid":
					f.source.discover = func(context.Context) ([]string, error) {
						return []string{savedTestAddress, "127.0.0.2:3333", "8.8.8.8:4242", "bad"}, nil
					}
				case "cooldown":
					f.source.lastDiscovery = time.Now()
				case "cancel":
					time.AfterFunc(time.Second, stop)
				case "different-path":
					f.source.timedOutPath = 42
				case "different-address":
					f.source.timedOutAddress = "127.0.0.3:4242"
				case "no-history":
					f.source.timedOutAddress = ""
				case "wrong-peer":
					f.connection.authenticate = func() (transport.AuthenticatedPeerContext, error) {
						return transport.AuthenticatedPeerContext{Role: transport.AuthenticatedPeerListener, CertificateSHA256: "other"}, nil
					}
				}
				start := time.Now()
				conn, err := f.source.next(ctx, f.options)
				if f.saves != 0 {
					t.Fatal("saved unexpected address")
				}
				switch mode {
				case "cancel":
					if !errors.Is(err, context.Canceled) || conn != nil || f.dials != 1 || time.Since(start) != time.Second {
						t.Fatal(conn, err, f.dials)
					}
				case "wrong-peer":
					if err == nil || conn != nil || f.connection.closes != 1 || f.dials != 2 || time.Since(start) != 1600*time.Millisecond {
						t.Fatal(conn, err, f.dials)
					}
				default:
					if err != nil || conn != f.connection || f.dials != 1 || time.Since(start) != delay+2*time.Second {
						t.Fatal(conn, err, f.dials, time.Since(start))
					}
					if mode == "cooldown" && f.discovers != 0 {
						t.Fatal("early lookup")
					}
					conn.Close()
				}
			})
		})
	}
}

func TestSamePathOnlyFullTCPTimeoutArmsFallback(t *testing.T) {
	for _, phase := range []string{"tcp", "tls_auth", "refused"} {
		t.Run(phase, func(t *testing.T) {
			f := newProductDialFixture()
			f.source.tlsConfig = &tls.Config{}
			f.source.discover = func(context.Context) ([]string, error) { return nil, nil }
			opt := productDialOptions{connect: func(ctx context.Context, d *agent.DialSource, address string) (agent.Connection, error) {
				a := netobserve.DialAttempt{Address: address, Phase: phase, Duration: 5 * time.Second, Err: context.DeadlineExceeded}
				if phase == "refused" {
					a.Phase = "tcp"
					a.Err = errors.New("refused")
				}
				if phase == "tcp" {
					a.Duration = 1500 * time.Millisecond
				}
				d.ObserveDial(a)
				return nil, a.Err
			}}
			if c, err := f.source.next(t.Context(), opt); err == nil || c != nil || f.source.timedOutAddress != "" {
				t.Fatal(c, err, f.source.timedOutAddress)
			}
		})
	}
}

func TestSamePathChangedDuringLookupKeepsPrimary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := repeatDialFixture(t, 3*time.Second, 0)
		f.source.timedOutAddress = savedTestAddress
		var path atomic.Uint64
		f.source.pathRevision = path.Load
		time.AfterFunc(time.Second, func() { path.Add(1) })
		start := time.Now()
		c, err := f.source.next(t.Context(), f.options)
		if err != nil || c != f.connection || time.Since(start) != 3*time.Second || f.saves != 0 || f.dials != 1 {
			t.Fatal(c, err, f.saves, f.dials)
		}
		c.Close()
	})
}
