package residentagent

import (
	"context"
	"net"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func (o *Operations) forgetConnectionLocked() error {
	if o.localAppData == "" {
		return nil
	}
	err := appsettings.SaveResume(o.localAppData, appsettings.Resume{ManualStop: true})
	if err != nil {
		o.resumeState = "FAILED"
		o.recordLocked("resume_save_failed")
	} else {
		o.resumeState = "SAVED"
	}
	return err
}

// Persist only the uniquely matched live trust entry. Both GUI and CLI use this
// operation; shutdown and update handoff preserve it, explicit disconnect clears it.
func (o *Operations) rememberConnectionLocked(alias, fingerprint string) bool {
	if o.localAppData == "" {
		return true
	}
	fail := func() bool {
		o.resumeState = "FAILED"
		o.recordLocked("resume_save_failed")
		return false
	}
	if o.trust == nil {
		return fail()
	}
	doc, err := o.trust.List()
	if err != nil {
		return fail()
	}
	var resume appsettings.Resume
	for _, peer := range doc.Peers {
		if peer.Alias != alias || peer.RevokedAt != nil {
			continue
		}
		if resume.Alias != "" {
			return fail()
		}
		if fingerprint != "" && peer.Fingerprint != fingerprint {
			return fail()
		}
		resume = appsettings.Resume{Alias: alias, Fingerprint: peer.Fingerprint}
	}
	if resume.Alias == "" {
		return fail()
	}
	if err = appsettings.SaveResume(o.localAppData, resume); err != nil {
		return fail()
	}
	o.resumeState = "SAVED"
	return true
}

// WorkspaceResume supplies fresh direct links and a live, nonblocking local
// permission check. Neither chooses the successor or destination.
type WorkspaceResume struct {
	Open  SelectionDial
	Ready func() bool
}

type recoveryCycle struct {
	available                              chan struct{}
	local, scope, candidate, target, token string
	voted                                  bool
	ready                                  func() bool
	cancel                                 context.CancelFunc
	// Diagnostic and lease state below is protected by Operations.mu.
	phase, missing, peer string
	term                 uint64
	live                 context.Context
	end                  context.CancelFunc
}

func (c *recoveryCycle) matches(s appsettings.PairState, scope string) bool {
	if s.Document.Local != c.local || scope != c.scope {
		return false
	}
	if s.Leader == nil {
		return !c.voted
	}
	return s.Leader.Scope == scope && s.Leader.Candidate == c.candidate && s.Leader.Target == c.target
}

func (c *recoveryCycle) allowed(o *Operations) bool {
	token, e := appsettings.RecoveryToken(o.localAppData)
	if e != nil || token != c.token {
		return false
	}
	r, e := appsettings.LoadResume(o.localAppData)
	return e == nil && !r.ManualStop
}

func (o *Operations) recoveryStatus(c *recoveryCycle, phase, missing string) {
	if c == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.recoveryLoop == c {
		c.phase, c.missing = phase, missing
	}
}

func (o *Operations) endRecoveryLease(c *recoveryCycle) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if c.end != nil {
		c.available = make(chan struct{})
		c.end()
		c.end = nil
		c.live = nil
		c.term = 0
	}
	if c.phase == "active" || c.phase == "witness" {
		c.phase = "network"
	}
}

// ResumeWorkspace cannot create a first vote. The exclusive journal checks
// the saved decision again after dialing, including a concurrent opt-out.
func (o *Operations) ResumeWorkspace(ctx context.Context, p WorkspaceResume) error {
	if p.Open == nil || p.Ready == nil || ctx == nil {
		return v1.ErrInvalid
	}
	s, e := appsettings.ReadPairState(o.localAppData)
	if e != nil {
		return e
	}
	if s.Leader == nil {
		return v1.ErrDenied
	}
	v := *s.Leader
	return o.superviseWorkspace(ctx, v, s, p)
}

// RunWorkspaceRecovery starts a locally reviewed plan with fresh queues.
func (o *Operations) RunWorkspaceRecovery(ctx context.Context, plan LeaderRecovery, open func(context.Context) (net.Conn, PairRun, error)) error {
	if ctx == nil || open == nil || !v1.ValidHex(plan.Candidate, 32) || !v1.ValidHex(plan.Target, 32) || plan.Candidate == plan.Target {
		return v1.ErrInvalid
	}
	s, e := appsettings.ReadPairState(o.localAppData)
	if e != nil {
		return e
	}
	_, scope, e := s.LeaderView()
	if e != nil {
		return e
	}
	other := plan.Candidate
	if other == s.Document.Local {
		other = plan.Target
	}
	p := WorkspaceResume{Ready: func() bool { return true }, Open: func(ctx context.Context, id string) (net.Conn, PairRun, error) {
		if id == other {
			return open(ctx)
		}
		if plan.Witness == nil {
			return nil, PairRun{}, v1.ErrDenied
		}
		return plan.Witness(ctx, id)
	}}
	return o.superviseWorkspace(ctx, appsettings.LeaderVote{Scope: scope, Candidate: plan.Candidate, Target: plan.Target}, s, p)
}

func (o *Operations) superviseWorkspace(parent context.Context, v appsettings.LeaderVote, initial appsettings.PairState, p WorkspaceResume) error {
	token, e := appsettings.RecoveryToken(o.localAppData)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stop := context.AfterFunc(o.root, cancel)
	defer stop()
	c := &recoveryCycle{
		available: make(chan struct{}), local: initial.Document.Local,
		scope: v.Scope, candidate: v.Candidate, target: v.Target,
		voted: initial.Leader != nil, token: token, ready: p.Ready, cancel: cancel,
	}
	o.mu.Lock()
	if o.recoveryLoop != nil || o.workspacePair || o.sessionDone != nil || o.workspaceChanging || o.manualStop || o.switchHold || o.sessionFaulted {
		o.mu.Unlock()
		return v1.ErrDenied
	}
	o.recoveryLoop = c
	o.mu.Unlock()
	defer func() { o.mu.Lock(); close(c.available); o.recoveryLoop = nil; o.mu.Unlock() }()
	delay := 100 * time.Millisecond
	for ctx.Err() == nil {
		o.mu.Lock()
		stopped := o.manualStop || o.switchHold || o.sessionFaulted || o.updateApplying || o.maintenancePaused || o.desktopChanging
		o.mu.Unlock()
		if stopped {
			return v1.ErrDenied
		}
		s, err := appsettings.ReadPairState(o.localAppData)
		if err != nil {
			return err
		}
		view, scope, err := s.LeaderView()
		if err != nil {
			return err
		}
		members := view.Spaces[view.Active].Members
		_, candidate := members[v.Candidate]
		_, target := members[v.Target]
		if !c.matches(s, scope) || !candidate || !target {
			return v1.ErrStale
		}
		other := v.Candidate
		if s.Document.Local == other {
			other = v.Target
		}
		if !c.allowed(o) {
			return v1.ErrDenied
		}
		release, err := o.drainJobs(ctx, true)
		if err != nil {
			return err
		}
		release()
		if !p.Ready() {
			o.recoveryStatus(c, "permission", "")
		} else {
			started := time.Now()
			err = o.resumeAttempt(ctx, c, p, other, view.Devices[other].Key)
			if err == nil {
				return nil
			}
			if time.Since(started) >= v1.LeaseTTL {
				delay = 100 * time.Millisecond
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, 2*time.Second)
	}
	return ctx.Err()
}

func (o *Operations) resumeAttempt(parent context.Context, c *recoveryCycle, p WorkspaceResume, other, pin string) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(context.Canceled)
	if o.inputGate != nil {
		o.recoveryStatus(c, "locked", "")
		release, e := o.inputGate.Admit(ctx, cancel)
		if e != nil {
			return e
		}
		defer release()
	}
	if ctx.Err() != nil || !c.allowed(o) || !p.Ready() {
		return v1.ErrDenied
	}
	o.recoveryStatus(c, "network", pin)
	bounded, stop := context.WithTimeout(ctx, 10*time.Second)
	raw, r, e := p.Open(bounded, other)
	expired := bounded.Err() != nil
	stop()
	if e != nil || expired || raw == nil || r.Review.Peer != pin || !c.allowed(o) || !p.Ready() {
		if raw != nil {
			raw.Close()
		}
		if e != nil {
			return e
		}
		return v1.ErrDenied
	}
	r.cycle = c
	r.Scope = c.scope
	r.Recovery = &LeaderRecovery{Candidate: c.candidate, Target: c.target, Witness: p.Open}
	return o.RunWorkspacePair(ctx, raw, r)
}
