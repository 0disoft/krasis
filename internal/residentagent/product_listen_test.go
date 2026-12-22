package residentagent

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
	"github.com/0disoft/krasis/internal/wininput"
)

func TestInterfaceRecoveryNeverWidensOrChoosesAmbiguousAddress(t *testing.T) {
	networks := func(ips ...string) []net.Addr {
		var out []net.Addr
		for _, ip := range ips {
			_, n, _ := net.ParseCIDR(ip + "/24")
			n.IP = net.ParseIP(ip)
			out = append(out, n)
		}
		return out
	}
	for _, test := range []struct {
		ips  []string
		want string
		fail bool
	}{
		{[]string{"192.168.1.2", "192.168.1.3"}, "192.168.1.2:45872", false},
		{[]string{"192.168.1.3"}, "192.168.1.3:45872", false},
		{[]string{"192.168.1.3", "192.168.1.4"}, "", true},
		{[]string{"8.8.8.8"}, "", true}, {nil, "", true},
	} {
		actual, err := chooseInterfaceAddress("192.168.1.2:45872", networks(test.ips...))
		if actual != test.want || (err != nil) != test.fail {
			t.Fatalf("actual=%s err=%v", actual, err)
		}
	}
}

func TestListenerRecoveryWakesAcceptAndKeepsSelectedBind(t *testing.T) {
	for _, changedIP := range []bool{false, true} {
		t.Run(map[bool]string{false: "same_ip_after_adapter_recovery", true: "changed_ip"}[changedIP], func(t *testing.T) {
			listener, err := agent.NewListenSource("127.0.0.1:0", &tls.Config{})
			if err != nil {
				t.Fatal(err)
			}
			p := truststore.ConnectionProfile{Fingerprint: "same", ConnectionSettings: truststore.ConnectionSettings{Address: listener.Address(), Edge: "RIGHT"}}
			_, port, _ := net.SplitHostPort(p.Address)
			desired := p.Address
			if changedIP {
				desired = net.JoinHostPort("127.0.0.2", port)
			}
			var recoverable atomic.Bool
			ctx, cancel := context.WithCancel(context.Background())
			saved := 0
			s := &productListen{listener: listener, address: p.Address, fingerprint: p.Fingerprint, ctx: ctx, cancel: cancel, done: make(chan struct{}), load: func() (truststore.ConnectionProfile, error) { return p, nil }, save: func(before truststore.ConnectionProfile, address string) error {
				if before.Address != p.Address {
					t.Fatal("stale save")
				}
				p.Address = address
				saved++
				return nil
			}, bind: func(address string) (agent.ConnectionSource, error) {
				return agent.NewListenSource(address, &tls.Config{})
			}, resolve: func(string, int) (string, error) {
				if recoverable.Load() {
					return desired, nil
				}
				return "", errors.New("adapter down")
			}}
			go s.watch()
			defer s.Close()
			pending, stop := context.WithTimeout(ctx, 3*time.Second)
			defer stop()
			if conn, err := s.Next(pending); conn != nil || err == nil {
				t.Fatal("unavailable adapter accepted")
			}
			// A pending accept on the previously bound address is interrupted by the watcher.
			if conn, err := listener.Next(pending); conn != nil || err == nil {
				t.Fatal("invalidated listener accepted")
			}
			recoverable.Store(true)
			attempt, cancelAttempt := context.WithTimeout(ctx, 100*time.Millisecond)
			defer cancelAttempt()
			if conn, err := s.Next(attempt); conn != nil || err == nil {
				t.Fatal("canceled accept succeeded")
			}
			if s.address != desired || s.listener == listener || saved != map[bool]int{false: 0, true: 1}[changedIP] {
				t.Fatalf("address=%s saved=%d", s.address, saved)
			}
		})
	}
}

func TestProductListenerSupervisorRecovery(t *testing.T) {
	serverTLS, clientTLS := productListenerTestTLS(t)
	for _, test := range []struct {
		name           string
		terminalAccept bool
		disconnect     bool
	}{
		{name: "initial_bind_failure"},
		{name: "terminal_accept_on_same_address", terminalAccept: true},
		{name: "manual_disconnect_after_bind_failure", disconnect: true},
		{name: "manual_disconnect_after_terminal_accept", terminalAccept: true, disconnect: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			socket, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer socket.Close()
			profile := truststore.ConnectionProfile{Fingerprint: "selected", ConnectionSettings: truststore.ConnectionSettings{
				Address: socket.Addr().String(), Edge: "RIGHT",
			}}
			backoff := agent.DefaultBackoffPolicy()
			retrying := make(chan time.Duration, 1)
			resume := make(chan struct{})
			acquired := make(chan error, 1)
			var binds atomic.Int32
			operations := testOperations(t, func(ctx context.Context, _ string, observer agent.SupervisorObserver) error {
				source, err := newProductListen(ctx, profile, serverTLS, func() (truststore.ConnectionProfile, error) {
					return profile, nil
				}, func(truststore.ConnectionProfile, string) error {
					return errors.New("same address should not be saved")
				}, nil, nil, nil)
				if err != nil {
					return err
				}
				bind := source.bind
				source.bind = func(address string) (agent.ConnectionSource, error) {
					if address != profile.Address {
						return nil, errors.New("bind changed the selected address")
					}
					if binds.Add(1) == 1 && test.terminalAccept {
						return &terminalProductListener{close: sync.OnceValue(socket.Close)}, nil
					}
					return bind(address)
				}
				config := agent.SupervisorConfig{Backoff: backoff, Now: time.Now, Observer: observer,
					Wait: func(ctx context.Context, delay time.Duration) error {
						if binds.Load() != 1 {
							return errors.New("listener acquisition failed after retry")
						}
						retrying <- delay
						select {
						case <-resume:
							return nil
						case <-ctx.Done():
							return ctx.Err()
						}
					},
				}
				return agent.RunSupervisor(ctx, config, agent.SupervisorDependencies{
					Source: source, Hook: lifecycleIdleHook{}, Input: wininput.NewInputAdapter(),
					Effects: agent.RuntimeEffects{}, Authorizer: agent.AuthenticatedPeerAuthorizer{},
					RunSession: func(ctx context.Context, _ agent.Config, deps agent.Dependencies) (agent.Result, error) {
						_, err := deps.Connection.AuthenticatedPeer()
						acquired <- err
						<-ctx.Done()
						return agent.Result{FinalState: control.StateLocal}, ctx.Err()
					},
				})
			})
			defer operations.SafeStop(context.Background())
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if result, err := operations.Connect(ctx, localapi.OperationRequest{PeerAlias: "peer"}); err != nil || result.Status != "COMPLETED" {
				t.Fatalf("connect = %+v, %v", result, err)
			}
			select {
			case delay := <-retrying:
				if delay != backoff.Initial || binds.Load() != 1 {
					t.Fatalf("first backoff = %v, bind attempts = %d", delay, binds.Load())
				}
			case <-ctx.Done():
				t.Fatal("listener failure did not reach supervisor backoff")
			}
			wantBinds := int32(1)
			if !test.disconnect {
				if !test.terminalAccept {
					if err := socket.Close(); err != nil {
						t.Fatal(err)
					}
				}
				close(resume)
				conn := dialRecoveredProductListener(t, ctx, profile.Address, clientTLS)
				defer conn.Close()
				select {
				case err := <-acquired:
					if err != nil {
						t.Fatalf("recovered connection was not authenticated: %v", err)
					}
				case <-ctx.Done():
					t.Fatal("supervisor did not acquire the recovered connection")
				}
				wantBinds = 2
			}
			if result, err := operations.Disconnect(ctx, localapi.OperationRequest{}); err != nil || result.Code != "disconnected" {
				t.Fatalf("disconnect = %+v, %v", result, err)
			}
			if status, err := operations.Status(ctx); err != nil || status.State != "LOCAL" {
				t.Fatalf("status after disconnect = %+v, %v", status, err)
			}
			if got := binds.Load(); got != wantBinds {
				t.Fatalf("bind attempts = %d, want %d", got, wantBinds)
			}
		})
	}
}

type terminalProductListener struct{ close func() error }

func (*terminalProductListener) Next(context.Context) (agent.Connection, error) {
	return nil, &agent.ListenAcceptError{Err: errors.New("terminal accept failure")}
}

func (listener *terminalProductListener) Close() error { return listener.close() }

func dialRecoveredProductListener(t *testing.T, ctx context.Context, address string, config *tls.Config) agent.Connection {
	t.Helper()
	dialer, err := agent.NewDialSource(address, config, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for {
		conn, err := dialer.Next(ctx)
		if err == nil {
			return conn
		}
		if agent.Wait(ctx, 10*time.Millisecond) != nil {
			t.Fatalf("could not authenticate to the recovered address: %v", err)
		}
	}
}

func productListenerTestTLS(t *testing.T) (*tls.Config, *tls.Config) {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "credentials")
	if _, err := peercredentials.Generate(directory, "127.0.0.1", time.Now()); err != nil {
		t.Fatal(err)
	}
	load := func(role string) (*tls.Config, error) {
		path := filepath.Join(directory, role)
		identity, roots, err := peercredentials.Load(filepath.Join(path, "ca.pem"), filepath.Join(path, "identity.pem"), filepath.Join(path, "identity-key.pem"))
		if err != nil {
			return nil, err
		}
		if role == "listener" {
			return transport.NewServerTLSConfig(identity, roots)
		}
		return transport.NewClientTLSConfig(identity, roots, "127.0.0.1")
	}
	server, err := load("listener")
	if err != nil {
		t.Fatal(err)
	}
	client, err := load("connector")
	if err != nil {
		t.Fatal(err)
	}
	return server, client
}

func TestColdListenerMatchesOriginalAdapterAndNetwork(t *testing.T) {
	p := truststore.ConnectionProfile{Fingerprint: "peer", ConnectionSettings: truststore.ConnectionSettings{Address: "192.168.5.9:45872", Edge: "RIGHT", RearmDistance: 128}}
	nic := net.Interface{Name: "wlan0", HardwareAddr: net.HardwareAddr{2, 1, 2, 3, 4, 5}, Index: 3, Flags: net.FlagUp}
	network := func(ip string) *net.IPNet { return &net.IPNet{IP: net.ParseIP(ip), Mask: net.CIDRMask(24, 32)} }
	digest, ok := adapterDigest(p, nic, network("192.168.5.9"))
	if !ok {
		t.Fatal("original adapter was not recorded")
	}
	nic.Index = 9
	other := nic
	other.HardwareAddr = net.HardwareAddr{2, 1, 2, 3, 4, 6}
	for _, tc := range []struct {
		name string
		nic  net.Interface
		ip   string
		want int
	}{
		{"renumbered", nic, "192.168.5.44", 9}, {"other adapter", other, "192.168.5.44", 0}, {"other subnet", nic, "192.168.6.44", 0}, {"public", nic, "8.8.8.8", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := []net.Addr{network(tc.ip)}
			got := matchAdapter(p, digest, []net.Interface{tc.nic}, func(*net.Interface) ([]net.Addr, error) { return current, nil })
			if got != tc.want {
				t.Fatalf("adapter %d, want %d", got, tc.want)
			}
			if got != 0 {
				address, err := chooseInterfaceAddress(p.Address, current)
				if err != nil || address != "192.168.5.44:45872" {
					t.Fatalf("address %s %v", address, err)
				}
				if _, err = chooseInterfaceAddress(p.Address, append(current, network("192.168.5.45"))); err == nil {
					t.Fatal("ambiguous adapter accepted")
				}
			}
		})
	}
}

func TestConfirmNetworkRequiresUniqueChangedLocalAddress(t *testing.T) {
	p := truststore.ConnectionProfile{Fingerprint: "peer", ConnectionSettings: truststore.ConnectionSettings{Address: "192.168.5.9:45872", Edge: "RIGHT"}}
	nic := net.Interface{Name: "wlan0", HardwareAddr: net.HardwareAddr{2, 1, 2, 3, 4, 5}, Index: 3, Flags: net.FlagUp}
	for _, tc := range []struct {
		name  string
		ips   []string
		count int
		want  bool
	}{
		{"changed", []string{"192.168.5.40"}, 1, true},
		{"duplicate", []string{"192.168.5.40"}, 2, false},
		{"ambiguous", []string{"192.168.5.40", "192.168.5.41"}, 1, false},
		{"unchanged", []string{"192.168.5.9"}, 1, false},
		{"other network", []string{"192.168.6.40"}, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var network []net.Addr
			for _, ip := range tc.ips {
				network = append(network, &net.IPNet{IP: net.ParseIP(ip), Mask: net.CIDRMask(24, 32)})
			}
			addrs := func(*net.Interface) ([]net.Addr, error) { return network, nil }
			nics := []net.Interface{nic, nic}[:tc.count]
			digest, ok := confirmedAdapter(p, nics, addrs)
			if ok != tc.want || ok && matchAdapter(p, digest, nics, addrs) != nic.Index {
				t.Fatalf("selected=%v", ok)
			}
		})
	}
}

func TestListenerPathHintRechecksBeforePoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		hints := make(chan struct{}, 1)
		results := make(chan string, 2)
		results <- "same"
		results <- "changed"
		s := &productListen{ctx: ctx, cancel: cancel, done: make(chan struct{}), address: "same", listener: correlationSource{}, pathChanged: hints, resolve: func(string, int) (string, error) { return <-results, nil }}
		go s.watch()
		defer s.Close()
		start := time.Now()
		for _, want := range []bool{false, true} {
			hints <- struct{}{}
			synctest.Wait()
			s.mu.Lock()
			got := s.invalidated
			s.mu.Unlock()
			if got != want || time.Since(start) != 0 {
				t.Fatal("unexpected listener invalidation", got, want)
			}
		}
	})
}
