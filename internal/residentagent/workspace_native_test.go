//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/agentlifecycle"
	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/wininput"
)

type previewHook struct {
	session  *wininput.SourceSession
	boundary wininput.BoundaryObserver
}
type previewDesktop struct {
	stall      *pauseDisplay
	address    chan agent.Connection
	sent       chan control.InputActionKind
	load       *motionLoad
	rejectPath bool
	motion     chan bool
	hooks      chan previewHook
	events     chan string
	armed      chan control.ReturnIntent
	returns    chan control.ReturnIntent
}

func newPreviewDesktop() *previewDesktop {
	return &previewDesktop{hooks: make(chan previewHook, 4), events: make(chan string, 64), armed: make(chan control.ReturnIntent, 4), returns: make(chan control.ReturnIntent, 4)}
}
func (d *previewDesktop) RunWithBoundary(ctx context.Context, session *wininput.SourceSession, b wininput.BoundaryObserver, ready func()) error {
	ready()
	d.hooks <- previewHook{session, b}
	<-ctx.Done()
	return ctx.Err()
}
func (d *previewDesktop) Press(_ context.Context, k control.PressedToken) error {
	if d.load != nil {
		d.load.press = time.Now()
	}
	d.events <- fmt.Sprintf("+%d", k.Code)
	return nil
}
func (d *previewDesktop) Release(_ context.Context, k control.PressedToken) error {
	d.events <- fmt.Sprintf("-%d", k.Code)
	return nil
}
func (d *previewDesktop) Move(_ context.Context, x, y int32) error {
	d.events <- fmt.Sprintf("move %d %d", x, y)
	return nil
}
func (d *previewDesktop) Wheel(_ context.Context, x, y int32) error {
	d.events <- fmt.Sprintf("wheel %d %d", x, y)
	return nil
}
func (*previewDesktop) PrepareEntry(context.Context, control.ScreenEdge) error { return nil }
func (*previewDesktop) CommitEntry()                                           {}
func (*previewDesktop) RollbackEntry(context.Context) (application.CursorRollbackOutcome, error) {
	return application.CursorRollbackNotRestored, nil
}
func (d *previewDesktop) ArmReturn(i control.ReturnIntent, _ control.ScreenEdge) error {
	d.armed <- i
	return nil
}
func (*previewDesktop) RearmReturn(control.ReturnIntent)             {}
func (*previewDesktop) DisarmReturn(control.ReturnIntent)            {}
func (d *previewDesktop) ReturnIntents() <-chan control.ReturnIntent { return d.returns }

// Replace the physical hook and input port only. Keep the session engine,
// product authorizer, TLS, lifecycle, journal and supervisor on both sides.
func (d *previewDesktop) runner(n pairNode) SessionRunner {
	return func(ctx context.Context, alias string, observer agent.SupervisorObserver) error {
		route := observer.(*sessionObserver)
		p, err := prepareProductConnectionMode(n.pairing.identities, n.pairing.trust, alias, true, localapi.PeerFingerprint(ctx))
		if err != nil {
			return err
		}
		source, err := route.native(&p)
		if err != nil {
			return err
		}
		defer source.Close()
		policy, err := n.pairing.trust.NewPeerPolicyMonitor(p.peer, time.Now())
		if err != nil {
			return err
		}
		route.ObserveInputCapabilities(n.run.Review.Peer, true)
		config := agent.DefaultConfig(control.BoundaryConfig{Edge: p.edge, ScreenWidth: 1000, ScreenHeight: 1000, RearmDistance: p.profile.Rearm()})
		if d.sent != nil {
			config.SourceObserver = d
		}
		config.EdgeOverlap = p.overlap
		config.Boundary.EdgeSpan = p.overlap.Local
		config.Liveness = &agent.LivenessPolicy{HeartbeatInterval: 250 * time.Millisecond, PeerTimeout: 2 * time.Second}
		return agent.RunSupervisor(ctx, agent.SupervisorConfig{Session: config, Backoff: agent.DefaultBackoffPolicy(), Now: time.Now, Wait: agent.Wait, Observer: observer}, agent.SupervisorDependencies{
			Source: &disconnectSource{ConnectionSource: observedSource{source, d.motion, d.address}, intent: ctx, log: n.operations.log}, Hook: d, Input: d, Effects: agent.RuntimeEffects{}, Authorizer: productAuthorizer{policy}, RunSession: source.wrap(agent.RunSession),
		})
	}
}

func previewRead[T any](t *testing.T, ctx context.Context, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-time.After(5 * time.Second):
		t.Fatal("no desktop event")
	}
	var v T
	return v
}

func (h previewHook) wait(t *testing.T, ctx context.Context, active bool) {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for h.session.Active() != active {
		if ctx.Err() != nil || time.Now().After(end) {
			t.Fatalf("source did not reach active=%t", active)
		}
		time.Sleep(time.Millisecond)
	}
}
func (h previewHook) cross(t *testing.T, ctx context.Context, from int) {
	t.Helper()
	delta, x := int32(1), int32(999)
	if from == 1 {
		delta, x = -1, 0
	}
	for _, pos := range []int32{500, x} {
		if err := h.boundary.Observe(control.InputAction{Kind: control.InputPointerMove, DeltaX: delta}, pos); err != nil {
			t.Fatal(err)
		}
	}
	h.wait(t, ctx, true)
}
func TestNativeWorkspaceRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	p := newPreviewPair(t, ctx)
	p.review(t, ctx, "activate")
	p.both(t, ctx, "activated")
	devices := [2]*previewDesktop{newPreviewDesktop(), newPreviewDesktop()}
	for i, n := range p.nodes {
		n.operations.runner = devices[i].runner(n)
	}
	p.review(t, ctx, "input")
	p.both(t, ctx, "input_starting")
	hooks := [2]previewHook{previewRead(t, ctx, devices[0].hooks), previewRead(t, ctx, devices[1].hooks)}
	for round := 0; round < 100; round++ {
		for from, h := range hooks {
			target := devices[1-from]
			h.cross(t, ctx, from)
			intent := previewRead(t, ctx, target.armed)
			if hooks[1-from].session.Active() {
				t.Fatal("two owners")
			}
			for _, sample := range []struct {
				action control.InputAction
				want   string
			}{
				{control.InputAction{Kind: control.InputKeyDown, Code: 29}, "+29"},
				{control.InputAction{Kind: control.InputKeyDown, Code: 0x1004d}, "+65613"},
				{control.InputAction{Kind: control.InputKeyDown, Code: 0x1004d}, "+65613"},
				{control.InputAction{Kind: control.InputKeyUp, Code: 0x1004d}, "-65613"},
				{control.InputAction{Kind: control.InputKeyUp, Code: 29}, "-29"},
				{control.InputAction{Kind: control.InputButtonDown, Code: 1}, "+1"},
				{control.InputAction{Kind: control.InputPointerMove, DeltaX: 7, DeltaY: -3}, "move 7 -3"},
				{control.InputAction{Kind: control.InputButtonUp, Code: 1}, "-1"},
				{control.InputAction{Kind: control.InputWheel, DeltaY: 120}, "wheel 0 120"},
			} {
				if !h.session.Offer(sample.action) {
					t.Fatal(round, from, "refused", sample.want)
				}
				if got := previewRead(t, ctx, target.events); got != sample.want {
					t.Fatal(round, from, got, sample.want)
				}
			}
			target.returns <- intent
			h.wait(t, ctx, false)
			if len(devices[from].events) != 0 {
				t.Fatal("input delivered to source")
			}
		}
	}
	t.Log("100 round trips per direction")
	hooks[0].cross(t, ctx, 0)
	previewRead(t, ctx, devices[1].armed)
	if !hooks[0].session.Offer(control.InputAction{Kind: control.InputKeyDown, Code: 30}) || previewRead(t, ctx, devices[1].events) != "+30" {
		t.Fatal("held key")
	}
	o := p.nodes[1].operations
	o.mu.Lock()
	o.inputBackend = "PROTECTED"
	o.mu.Unlock()
	if !o.handleProtectedTransition(agentlifecycle.EventSessionLock) {
		t.Fatal("lock was not handled")
	}
	if previewRead(t, ctx, devices[1].events) != "-30" {
		t.Fatal("lock did not release key")
	}
	for i, d := range devices {
		fresh := previewRead(t, ctx, d.hooks)
		if fresh.session == hooks[i].session || hooks[i].session.Offer(control.InputAction{Kind: control.InputKeyDown, Code: 33}) {
			t.Fatal("old queue survived")
		}
		hooks[i] = fresh
	}
	hooks[1].cross(t, ctx, 1)
	previewRead(t, ctx, devices[0].armed)
	if !hooks[1].session.Offer(control.InputAction{Kind: control.InputButtonDown, Code: 1}) || previewRead(t, ctx, devices[0].events) != "+1" {
		t.Fatal("resume failed")
	}
	if _, err := p.nodes[1].operations.Disconnect(ctx, localapi.OperationRequest{}); err != nil {
		t.Fatal(err)
	}
	if previewRead(t, ctx, devices[0].events) != "-1" {
		t.Fatal("disconnect did not release button")
	}
	for _, n := range p.nodes {
		n.operations.mu.Lock()
		done := n.operations.sessionDone
		n.operations.mu.Unlock()
		if done != nil {
			previewRead(t, ctx, done)
		}
		if s := pairState(t, n); s.Outstanding || s.Floor < 3 {
			t.Fatal("unconfirmed release or term reused")
		}
	}
	p.review(t, ctx, "withdraw")
	p.both(t, ctx, "withdrawn")
}

func TestNativeWorkspaceUnverifiedRelease(t *testing.T) {
	p := newPreviewPair(t, t.Context())
	p.review(t, t.Context(), "activate")
	p.both(t, t.Context(), "activated")
	n := p.nodes[0]
	j, e := appsettings.OpenPairJournal(n.operations.localAppData)
	if e != nil {
		t.Fatal(e)
	}
	term := j.State().Floor + 1
	if e = j.Reserve(term, false); e != nil {
		t.Fatal(e)
	}
	s := nativePairSource{journal: j, term: term}
	run := s.wrap(func(context.Context, agent.Config, agent.Dependencies) (agent.Result, error) {
		return agent.Result{FinalState: control.StateLocal}, nil
	})
	if _, e = run(t.Context(), agent.Config{}, agent.Dependencies{}); !errors.Is(e, agent.ErrRecoveryUnverified) {
		t.Fatal(e)
	}
	if !pairState(t, n).Outstanding {
		t.Fatal("unverified release cleared")
	}
	for _, intent := range []string{"input", "withdraw"} {
		q := p.requests[0]
		q.Intent = intent
		q.Approval = ""
		if r, e := p.clients[0].Cutover(t.Context(), q); e != nil || r.Code != "blocked" {
			t.Fatal(intent, r.Code, e)
		}
	}
}

func TestNativeWorkspacePermissionOnRecovery(t *testing.T) {
	ctx := t.Context()
	p := newPreviewPair(t, ctx)
	p.review(t, ctx, "activate")
	p.both(t, ctx, "activated")
	p.review(t, ctx, "input")
	o := p.nodes[0].operations
	fp := p.requests[0].Review.Peer
	waiting, expire := make(chan struct{}), make(chan struct{})
	o.runner = func(ctx context.Context, _ string, observer agent.SupervisorObserver) error {
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorBackoff})
		observer.(*sessionObserver).ObserveInputPermission(fp, true)
		close(waiting)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-expire:
			return wininput.ErrWaylandPermissionExpired
		}
	}
	if r, e := p.clients[0].Cutover(ctx, p.requests[0]); e != nil || r.Code != "input_starting" {
		t.Fatal(r, e)
	}
	previewRead(t, ctx, waiting)
	o.mu.Lock()
	done := o.sessionDone
	o.mu.Unlock()
	if s := o.peerInputState(fp); s != peerupdate.InputWaitingPermission {
		t.Fatal("waiting", s)
	}
	close(expire)
	previewRead(t, ctx, done)
	if s := o.peerInputState(fp); s != peerupdate.InputPermissionExpired {
		t.Fatal("expired", s)
	}
}

type lostPreviewWorker struct{ *previewDesktop }

func (*lostPreviewWorker) Heartbeat(context.Context) error { return errPrivilegedInput }
func (*lostPreviewWorker) Close() error                    { return errPrivilegedInput }

func TestNativeWorkspaceWorkerLost(t *testing.T) {
	worker := &privilegedLeaseInput{client: &lostPreviewWorker{newPreviewDesktop()}}
	run := worker.sessionRunner(func(context.Context, agent.Config, agent.Dependencies) (agent.Result, error) {
		return agent.Result{FinalState: control.StateLocal}, nil
	}, true)
	_, err := run(t.Context(), agent.Config{}, agent.Dependencies{})
	if !errors.Is(err, agent.ErrRecoveryUnverified) || !errors.Is(err, errPrivilegedInput) {
		t.Fatal(err)
	}
}

type observedSource struct {
	agent.ConnectionSource
	motion  chan bool
	address chan agent.Connection
}

func (o observedSource) Next(ctx context.Context) (agent.Connection, error) {
	conn, err := o.ConnectionSource.Next(ctx)
	if err == nil && o.address != nil {
		select {
		case o.address <- conn:
		case <-ctx.Done():
		}
	}
	if err == nil && o.motion != nil {
		select {
		case o.motion <- conn.(interface{ SeparateMotion() bool }).SeparateMotion():
		case <-ctx.Done():
		}
	}
	return conn, err
}
