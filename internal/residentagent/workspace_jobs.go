package residentagent

import (
	"context"
	"net"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// Jobs never own the input journal. The ID also names the private spool,
// so even opposite directions cannot use the same local ID concurrently.
type workspaceJob struct {
	cancel     context.CancelCauseFunc
	done       chan struct{}
	publishing bool
}

func (base *pairLink) reviewJob(localAppData string, state appsettings.PairState, r PairRun, m transport.PairDecision, listener bool, validate func() error) (*pairLink, error) {
	// A separate phase prevents an older peer from committing a lease term.
	m.Phase = "data-job-v1"
	if r.Transfer.File != nil {
		m.Phase = "data-file-v1"
	}
	m.Operation = v1.SeedID("job", m.Operation+r.Transfer.ID)
	base.jobOperation = m.Operation
	base.validateJob = func() error {
		if err := validate(); err != nil {
			return err
		}
		live, e := appsettings.ReadPairState(localAppData)
		if e != nil {
			return e
		}
		if live.Digest != state.Digest || live.Document.Revision != state.Document.Revision {
			return v1.ErrStale
		}
		return jobView(live, r)
	}
	if _, err := base.ExchangePair(m, listener); err != nil {
		return nil, err
	}
	return base, base.validateJob()
}

func (o *Operations) runWorkspaceJob(parent context.Context, raw net.Conn, r PairRun) error {
	if r.Recovery != nil || r.selection || r.Port != nil || r.Actions != nil {
		return v1.ErrInvalid
	}
	id := r.Transfer.ID
	o.mu.Lock()
	var lease context.Context
	if c := o.recoveryLoop; c != nil {
		if r.restoredTerm != 0 && r.restoredTerm != c.term || c.live == nil || c.live.Err() != nil || c.phase != "active" || c.peer != r.Review.Peer || r.Transfer.File == nil || !r.Transfer.File.Restore || r.Transfer.File.Approval != (peerupdate.FileReplacement{}) {
			o.mu.Unlock()
			return v1.ErrDenied
		}
		lease = c.live
		r.restoredTerm = c.term
	} else if r.restoredTerm != 0 {
		o.mu.Unlock()
		return v1.ErrStale
	}
	native := o.sessionOutcome != nil && o.sessionOutcome.nativeWorkspace
	if o.workspaceChanging || o.workspaceJobs[id] != nil || len(o.workspaceJobs) >= 4 ||
		(o.workspacePair || o.sessionDone != nil) && !o.workspaceInputOnly && !native && lease == nil ||
		o.inputSwitch != nil || o.sessionFaulted || o.updateApplying || o.manualStop || o.switchHold || o.desktopChanging || o.maintenancePaused || o.root.Err() != nil {
		o.mu.Unlock()
		return v1.ErrDenied
	}
	if o.workspaceJobs == nil {
		o.workspaceJobs = make(map[string]*workspaceJob)
	}
	ctx, cancel := context.WithCancelCause(parent)
	job := &workspaceJob{cancel: cancel, done: make(chan struct{})}
	o.workspaceJobs[id] = job
	o.mu.Unlock()
	if lease != nil {
		stop := context.AfterFunc(lease, func() { cancel(v1.ErrStale) })
		defer stop()
	}
	stopRoot := context.AfterFunc(o.root, func() { cancel(context.Canceled) })
	stopIO := context.AfterFunc(ctx, func() { raw.Close() })
	defer func() {
		stopRoot()
		stopIO()
		cancel(context.Canceled)
		o.mu.Lock()
		delete(o.workspaceJobs, id)
		close(job.done)
		o.mu.Unlock()
	}()
	if o.inputGate != nil {
		release, e := o.inputGate.Admit(ctx, cancel)
		if e != nil {
			return e
		}
		defer release()
	}
	initial, e := appsettings.ReadPairState(o.localAppData)
	if e != nil {
		return e
	}
	if e = jobView(initial, r); e != nil {
		return e
	}
	link, e := o.openPair(ctx, raw, r, nil, initial, nil)
	if e != nil {
		return e
	}
	link.beforePublish = func() error {
		if e := link.validateJob(); e != nil {
			return e
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		if lease != nil && lease.Err() != nil || o.workspaceChanging || ctx.Err() != nil || o.root.Err() != nil || o.updateApplying || o.desktopChanging {
			return v1.ErrDenied
		}
		job.publishing = true
		return nil
	}
	link.desktop = o.updates
	return link.transfer(ctx, o.localAppData, *r.Transfer, r.Sending)
}

// The active input peer and term may change without changing the job.
// A selection digest binds all members, grants, displays and revisions.
func jobView(s appsettings.PairState, r PairRun) error {
	if r.restoredTerm != 0 {
		if s.Leader == nil || !s.Outstanding || s.Floor != r.restoredTerm || s.Leader.Term+1 != s.Floor {
			return v1.ErrStale
		}
	} else if s.Leader != nil {
		return v1.ErrStale
	}
	if !s.Committed || s.Retired || s.Pending != nil || s.Split.Digest != "" || s.Stage != r.Stage || s.Operation != r.Operation || s.CurrentPlan() != r.Review.Plan {
		return v1.ErrStale
	}
	if s.Selection != nil {
		d, e := s.Selection.Current()
		if e != nil {
			return e
		}
		scope, e := d.HandoffDigest()
		if e != nil || scope != r.Scope {
			return v1.ErrStale
		}
	} else if r.Scope != "" {
		return v1.ErrStale
	}
	return nil
}

// Do not hold Operations.mu across disk, TLS, or user callbacks.
// Once a publication has won the gate, a new vote must wait for a retry.
func (o *Operations) drainWorkspaceJobs(ctx context.Context) (func(), error) {
	return o.drainJobs(ctx, false)
}

// Recovery can wait for an already authorized publication. Explicit
// membership votes still reject the conflict and require a fresh request.
func (o *Operations) drainJobs(ctx context.Context, waitForPublication bool) (func(), error) {
	o.mu.Lock()
	if o.workspaceChanging {
		o.mu.Unlock()
		return nil, v1.ErrDenied
	}
	for _, j := range o.workspaceJobs {
		if j.publishing && !waitForPublication {
			o.mu.Unlock()
			return nil, v1.ErrDenied
		}
	}
	o.workspaceChanging = true
	var pending []<-chan struct{}
	for _, j := range o.workspaceJobs {
		pending = append(pending, j.done)
		if !j.publishing {
			j.cancel(v1.ErrStale)
		}
	}
	o.mu.Unlock()
	release := func() { o.mu.Lock(); o.workspaceChanging = false; o.mu.Unlock() }
	for _, done := range pending {
		select {
		case <-done:
		case <-ctx.Done():
			release()
			return nil, ctx.Err()
		}
	}
	return release, nil
}

// ResumeWorkspaceFile waits without opening a socket or locking the spool.
// A lost lease invalidates the dial as well as the transfer. A new request
// must re-open the verified checkpoint, never replay a publication.
func (o *Operations) ResumeWorkspaceFile(ctx context.Context, r PairRun, open func(context.Context) (net.Conn, error)) error {
	if ctx == nil || open == nil || r.Transfer == nil || !r.Transfer.Independent || r.Transfer.File == nil || !r.Transfer.File.Restore {
		return v1.ErrInvalid
	}
	o.mu.Lock()
	c := o.recoveryLoop
	// The approved plan fixes the endpoints even before the first vote.
	if c == nil || (c.local != c.candidate && c.local != c.target) {
		o.mu.Unlock()
		return v1.ErrDenied
	}
	available := c.available
	o.mu.Unlock()
	// Waiting for a new lease and dialing both consume the original offer lifetime.
	ctx, expire := context.WithDeadline(ctx, r.Transfer.File.Until)
	defer expire()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-available:
	}
	o.mu.Lock()
	if o.recoveryLoop != c || c.available != available || c.live == nil || c.live.Err() != nil || c.phase != "active" || r.Review.Peer != c.peer {
		o.mu.Unlock()
		return v1.ErrStale
	}
	lease := c.live
	r.restoredTerm = c.term
	o.mu.Unlock()
	attempt, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(lease, cancel)
	defer stop()
	if err := attempt.Err(); err != nil {
		return err
	}
	if !c.ready() || !c.allowed(o) {
		return v1.ErrDenied
	}
	if err := attempt.Err(); err != nil {
		return err
	}
	raw, e := open(attempt)
	if e == nil {
		e = attempt.Err()
	}
	if e != nil {
		if raw != nil {
			raw.Close()
		}
		return e
	}
	return o.RunWorkspacePair(attempt, raw, r)
}
