package inputworker

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/loginagent"
)

// The gate serializes pre-login owner transitions and authenticated input
// admission. No ordinary lease may run until pre-login retirement is confirmed.
type loginServiceGate struct {
	mu        sync.Mutex
	owner     *loginagent.Owner
	console   func() (loginagent.Console, error)
	selection func() (loginagent.Selection, error)
	now       func() time.Time // Optional test clock; production uses time.Now.
	lastHold  loginGateHold    // Accessed only while holding mu.
}

type loginAdmissionProfileKey struct{}
type loginGateCallerKey struct{}

type loginGateHold struct {
	caller             handoff.LoginGateCaller
	acquired, released time.Time
}

func (g *loginServiceGate) clock() func() time.Time {
	if g.now != nil {
		return g.now
	}
	return time.Now
}

func (g *loginServiceGate) unlock(caller handoff.LoginGateCaller, acquired time.Time, now func() time.Time) {
	g.lastHold = loginGateHold{caller: caller, acquired: acquired, released: now()}
	g.mu.Unlock()
}

func (g *loginServiceGate) reconcile(ctx context.Context) error {
	// The single policy poller reads protected metadata without owning input
	// admission. A delayed file/ACL query has no worker or input authority.
	// Serialize only the resulting owner transition; Reconcile and Start still
	// independently revalidate the current console and protected grant.
	selection, err := g.selection()
	if err != nil {
		selection = loginagent.Selection{}
	}
	if idle, pollErr := g.owner.PollIdle(ctx, selection); idle {
		return pollErr
	}
	g.mu.Lock()
	now := g.clock()
	defer g.unlock(handoff.LoginGatePolicy, now(), now)
	return errors.Join(err, g.owner.Reconcile(ctx, selection))
}

func (g *loginServiceGate) admit(ctx context.Context) error {
	profile, _ := ctx.Value(loginAdmissionProfileKey{}).(*handoff.ServiceReadinessProfile)
	now := g.clock()
	started := now()
	g.mu.Lock()
	acquired := now()
	caller, _ := ctx.Value(loginGateCallerKey{}).(handoff.LoginGateCaller)
	if caller == handoff.LoginGateUnknown {
		caller = handoff.LoginGateInput
	}
	defer g.unlock(caller, acquired, now)
	profile.Record(handoff.ServiceLoginGateWait, acquired.Sub(started))
	// A waiter may encounter several owners. Attribute only the portion
	// that actually overlapped the last completed hold.
	if profile != nil && g.lastHold.caller != handoff.LoginGateUnknown {
		from := started
		if g.lastHold.acquired.After(from) {
			from = g.lastHold.acquired
		}
		overlap := max(0, min(g.lastHold.released.Sub(from), acquired.Sub(started)))
		micros := uint32(min(overlap, handoff.Window).Microseconds())
		if micros != 0 {
			profile.LoginGateLastHolder, profile.LoginGateOverlapMicros = g.lastHold.caller, micros
		}
	}
	var consoleElapsed time.Duration
	defer func() { profile.Record(handoff.ServiceLoginConsoleRead, consoleElapsed) }()
	read := func() (loginagent.Console, error) {
		started := now()
		console, err := g.console()
		consoleElapsed += now().Sub(started)
		return console, err
	}
	before, err := read()
	if err != nil || before.State != loginagent.UserSession || before.Session == 0 || before.Session == ^uint32(0) {
		return ErrAuthority
	}
	retired, err := g.owner.Retire(ctx)
	if err != nil {
		return errors.Join(ErrRecovery, err)
	}
	// With no owner there was no lifetime transition to outlive the fresh
	// console observation. Avoid a second WTS RPC on every ordinary lease/hint.
	// g.mu excludes policy reconciliation/starts until admission returns.
	// Actual retirement can take seconds and always requires a new observation.
	if retired {
		after, err := read()
		if err != nil || after != before {
			return ErrAuthority
		}
	}
	return ctx.Err()
}

func runLoginService(ctx context.Context, gate *loginServiceGate, regular func(context.Context, func(context.Context) error) error) (result error) {
	if ctx == nil || gate == nil || gate.owner == nil || gate.console == nil || gate.selection == nil || regular == nil {
		return ErrAuthority
	}
	defer func() { result = errors.Join(result, gate.owner.Close()) }()
	// Ordinary observation/start failures disable only the pre-login owner.
	// Unconfirmed cleanup fences the entire service, including normal leases.
	if err := gate.reconcile(ctx); errors.Is(err, loginagent.ErrRecovery) || errors.Is(err, ErrRecovery) {
		return err
	}
	lifetime, cancel := context.WithCancel(ctx)
	defer cancel()
	monitor := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-lifetime.Done():
				monitor <- nil
				return
			case <-ticker.C:
				if err := gate.reconcile(lifetime); errors.Is(err, loginagent.ErrRecovery) || errors.Is(err, ErrRecovery) {
					cancel()
					monitor <- err
					return
				}
			}
		}
	}()
	result = regular(lifetime, gate.admit)
	cancel()
	return errors.Join(result, <-monitor)
}
