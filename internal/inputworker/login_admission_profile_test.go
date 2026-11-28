package inputworker

import (
	"bytes"
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/loginagent"
)

func TestLoginAdmissionAttributesPolicyReadHoldingGate(t *testing.T) {
	console := loginagent.Console{Session: 1, State: loginagent.UserSession}
	reading, release := make(chan struct{}), make(chan struct{})
	worker := &serviceLoginWorker{done: make(chan struct{})}
	beforeLogin := true
	owner, err := loginagent.New(loginagent.Dependencies{
		Read: func() (loginagent.Console, error) {
			if beforeLogin {
				return loginagent.Console{Session: 1, State: loginagent.BeforeLogin}, nil
			}
			close(reading)
			<-release
			return console, nil
		},
		Start: func(ctx context.Context, _ uint32, _ [32]byte) (loginagent.Worker, error) {
			worker.ctx = ctx
			return worker, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	gate := &loginServiceGate{owner: owner, console: func() (loginagent.Console, error) { return console, nil },
		selection: func() (loginagent.Selection, error) {
			return loginagent.Selection{Enabled: true, Profile: [32]byte{1}}, nil
		}}
	if err := gate.reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	beforeLogin = false
	var micros atomic.Int64
	waitStarted := make(chan struct{})
	gate.now = func() time.Time {
		value := micros.Load()
		if value == 13_000 {
			micros.Store(350_000)
			close(waitStarted)
		}
		return time.UnixMicro(value)
	}
	done := make(chan error, 1)
	go func() { done <- gate.reconcile(context.Background()) }()
	<-reading
	micros.Store(13_000)
	go func() {
		<-waitStarted
		close(release)
	}()
	var profile handoff.StartupProfile
	ctx := context.WithValue(context.Background(), loginAdmissionProfileKey{}, &profile.ServiceReadiness)
	if err := gate.admit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	p := profile.ServiceReadiness
	if p.Micros[handoff.ServiceLoginGateWait] != 337_000 ||
		p.LoginGateLastHolder != handoff.LoginGatePolicy || p.LoginGateOverlapMicros != 337_000 {
		t.Fatal("policy read was not attributed to the overlapping gate hold", p)
	}
	profile.Record(handoff.ServiceLaunch, time.Millisecond)
	var wire bytes.Buffer
	if err := writeStartupReady(&wire, profile); err != nil {
		t.Fatal(err)
	}
	if wire.Len() != startupReadyLoginHolderSize || string(wire.Bytes()[:4]) != "KRDB" {
		t.Fatal("unexpected readiness envelope")
	}
	packet := append([]byte(nil), wire.Bytes()...)
	wire.WriteByte('S')
	got, err := readStartupReady(&wire)
	if err != nil || got == nil || *got != profile || wire.String() != "S" {
		t.Fatal("round-trip lost attribution or consumed the following frame", got, err)
	}
	packet[startupReadyAdmissionSize] = byte(handoff.LoginGatePreparation) + 1
	if got, err := readStartupReady(bytes.NewReader(packet)); got != nil || err != nil {
		t.Fatal("invalid holder diagnostics changed readiness", got, err)
	}
}

func TestLoginAdmissionSeparatesGateWaitAndFreshConsoleRead(t *testing.T) {
	var state atomic.Uint32
	state.Store(uint32(loginagent.UserSession))
	var starts atomic.Int32
	gate := serviceLoginGate(t, &state, &serviceLoginWorker{done: make(chan struct{})}, &starts)
	defer gate.owner.Close()
	var micros atomic.Int64
	clockStarted := make(chan struct{})
	var clockCalls atomic.Int32
	gate.now = func() time.Time {
		value := micros.Load()
		if clockCalls.Add(1) == 1 {
			close(clockStarted)
		}
		return time.UnixMicro(value)
	}
	gate.console = func() (loginagent.Console, error) {
		micros.Store(220_000)
		return loginagent.Console{Session: 1, State: loginagent.UserSession}, nil
	}
	gate.mu.Lock()
	go func() { <-clockStarted; micros.Store(180_000); gate.mu.Unlock() }()
	var profile handoff.ServiceReadinessProfile
	ctx := context.WithValue(context.Background(), loginAdmissionProfileKey{}, &profile)
	if err := gate.admit(ctx); err != nil {
		t.Fatal(err)
	}
	if !profile.Valid() || profile.Micros[handoff.ServiceLoginGateWait] != 180_000 || profile.Micros[handoff.ServiceLoginConsoleRead] != 40_000 {
		t.Fatal("gate contention conflated with fresh WTS queries", profile)
	}
}

func TestExtendedAdmissionReceiptKeepsLegacySizeAndFollowingFrame(t *testing.T) {
	var profile handoff.StartupProfile
	profile.Record(handoff.ServiceLaunch, time.Millisecond)
	profile.ServiceReadiness.Record(handoff.ServiceLoginAdmission, 220*time.Millisecond)
	profile.ServiceReadiness.Record(handoff.ServiceLoginGateWait, 180*time.Millisecond)
	profile.ServiceReadiness.Record(handoff.ServiceLoginConsoleRead, 40*time.Millisecond)
	var wire bytes.Buffer
	if err := writeStartupReady(&wire, profile); err != nil {
		t.Fatal(err)
	}
	packet := append([]byte(nil), wire.Bytes()...)
	if len(packet) != startupReadyAdmissionSize || string(packet[:4]) != "KRDA" {
		t.Fatal("missing bounded admission receipt")
	}
	reader := bytes.NewReader(append(packet, 'S'))
	got, err := readStartupReady(reader)
	if err != nil || got == nil || *got != profile {
		t.Fatal("lost service measurements", got, err)
	}
	if next, err := reader.ReadByte(); err != nil || next != 'S' {
		t.Fatal("consumed following frame")
	}
	for n := 8; n < len(packet); n++ {
		if _, err := readStartupReady(bytes.NewReader(packet[:n])); !errors.Is(err, ErrProtocol) {
			t.Fatal("accepted truncated receipt", n, err)
		}
	}
	for _, offset := range []int{startupReadyImageHashSize, startupReadyImageHashSize + 1, startupReadyImageHashSize + 7} {
		bad := append([]byte(nil), packet...)
		bad[offset] = 4 // Unknown sub-stage or nonzero reserved byte.
		if _, err := readStartupReady(bytes.NewReader(bad)); !errors.Is(err, ErrProtocol) {
			t.Fatal("accepted malformed admission receipt", offset, err)
		}
	}
	if startupReadyServiceSize != startupReadyWaitSize+28 || startupReadyImageHashSize != startupReadyNativeSize+36 {
		t.Fatal("legacy ABI grew")
	}
}
