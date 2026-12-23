package residentagent

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peer"
)

// Exercise actual prefetch, timeout policy, candidate validation and save.
// Only the network I/O and storage are simulated. The old IP drops SYNs.
func TestRecoveryTargetAddressChange(t *testing.T) {
	_, client := productListenerTestTLS(t)
	synctest.Test(t, func(t *testing.T) {
		var samples []time.Duration
		for i := range 200 {
			f := newProductDialFixture()
			f.source.tlsConfig = client
			f.source.pathRevision = func() uint64 { return 1 }
			f.options.now = time.Now
			f.source.discover = func(context.Context) ([]string, error) {
				time.Sleep(1500 * time.Millisecond)
				return []string{"127.0.0.2:4242"}, nil
			}
			f.options.dial = func(ctx context.Context, addr string, timeout time.Duration) (agent.Connection, error) {
				if addr == "127.0.0.1:4242" {
					dialer, err := f.source.addressDialer(addr, timeout)
					if err != nil {
						return nil, err
					}
					if dialer.TCPTimeout <= 0 {
						t.Fatal("missing TCP budget")
					}
					time.Sleep(dialer.TCPTimeout)
					return nil, context.DeadlineExceeded
				}
				time.Sleep(time.Duration(50+i%151) * time.Millisecond)
				return f.connection, ctx.Err()
			}
			start := time.Now()
			c, err := f.source.next(t.Context(), f.options)
			if err != nil || c != f.connection || f.saves != 1 || f.source.recent[0] != "127.0.0.2:4242" {
				t.Fatalf("migration %d: %v", i, err)
			}
			samples = append(samples, time.Since(start))
			if err := c.Close(); err != nil || f.connection.closes != 1 {
				t.Fatal("connection ownership", err)
			}
			if f.source.primaryTCPTimeout() != savedAddressTCPTimeout {
				t.Fatal("shortened subsequent attempt")
			}
		}
		slices.Sort(samples)
		p95 := samples[(95*len(samples)+99)/100-1]
		t.Logf("virtual stale IP: n=%d p95=%s cause=TCP timeout", len(samples), p95)
		if p95 > 2*time.Second {
			t.Fatalf("IP recovery exceeds 2s: %s", p95)
		}
	})
}

func TestRecoveryTargetStopDuringBackoff(t *testing.T) {
	for _, maintenance := range []bool{true, false} {
		o, s := reconnectFixture(t)
		started := make(chan struct{})
		o.runner = func(ctx context.Context, _ string, observer agent.SupervisorObserver) error {
			observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
			observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorBackoff, FailureKind: "acquire", RetryAfter: 30 * time.Second})
			close(started)
			<-ctx.Done()
			return context.Cause(ctx)
		}
		req := localapi.OperationRequest{PeerAlias: s.Alias, Fingerprint: s.Fingerprint, AutomaticResume: true}
		if r, err := o.Connect(t.Context(), req); err != nil || r.Code != "connect_started" {
			t.Fatal(r, err)
		}
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("missing backoff")
		}
		if r, err := o.Disconnect(t.Context(), localapi.OperationRequest{MaintenanceStop: maintenance}); err != nil || r.Status != "COMPLETED" {
			t.Fatal(r, err)
		}
		saved, err := appsettings.LoadResume(o.localAppData)
		if err != nil || saved.ManualStop == maintenance || maintenance && saved != s {
			t.Fatal("wrong persisted intent", saved, err)
		}
		// A new runner reopens the settings as it would after an update.
		next, _ := reconnectFixture(t)
		next.localAppData = o.localAppData
		restored := make(chan struct{}, 1)
		next.runner = func(ctx context.Context, alias string, observer agent.SupervisorObserver) error {
			if alias != s.Alias {
				return context.Canceled
			}
			observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
			restored <- struct{}{}
			<-ctx.Done()
			return context.Cause(ctx)
		}
		r, err := next.Connect(t.Context(), req)
		if err != nil || maintenance != (r.Code == "connect_started") {
			t.Fatal(maintenance, r, err)
		}
		if maintenance {
			select {
			case <-restored:
			case <-time.After(3 * time.Second):
				t.Fatal("update did not restore the selected session")
			}
		}
		if !maintenance && (r.Status != "REJECTED" || next.sessionDone != nil) {
			t.Fatal("manual stop was undone")
		}
	}
}

func TestRecoveryTargetSimultaneousJoin(t *testing.T) {
	o, s := reconnectFixture(t)
	started := make(chan *sessionObserver, 2)
	dropped := make(chan struct{}, 1)
	o.runner = func(ctx context.Context, _ string, observer agent.SupervisorObserver) error {
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
		started <- observer.(*sessionObserver)
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-dropped:
			return peer.ErrPeerDisconnectRequested
		}
	}
	var previous *sessionObserver
	for i := range 50 {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		gate := make(chan struct{})
		local, remote := make(chan string, 1), make(chan string, 1)
		go func() {
			<-gate
			r, err := o.Connect(ctx, localapi.OperationRequest{PeerAlias: s.Alias, Fingerprint: s.Fingerprint, AutomaticResume: true})
			if err != nil {
				local <- err.Error()
				return
			}
			local <- r.Code
		}()
		go func() { <-gate; remote <- o.connectForPeer(ctx, s.Fingerprint) }()
		close(gate)
		localCode, remoteCode := <-local, <-remote
		cancel()
		if remoteCode != "connected" || (localCode != "already_active" && localCode != "connect_started") {
			t.Fatalf("round %d: local=%s remote=%s", i, localCode, remoteCode)
		}
		current := <-started
		if previous != nil {
			previous.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorBackoff, FailureKind: "session"})
			previous.observeListener("address_listener_bind_failed")
		}
		o.mu.Lock()
		valid := o.sessionDone == current.done && o.stateLocked() == "CONNECTED" && o.listenerStage == "" && o.counters["connect_started"] == uint64(i+1)
		o.mu.Unlock()
		if !valid {
			t.Fatal("duplicate session or stale callback", i)
		}
		dropped <- struct{}{}
		select {
		case <-current.done:
		case <-time.After(3 * time.Second):
			t.Fatal("session owner was not joined", i)
		}
		previous = current
	}
	t.Log("50 local/peer races: single owner, stale callbacks ignored, all runners joined")
}
