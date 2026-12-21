package residentagent

import (
	"context"
	"math"
	"net"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// LeaderRecovery is an independently reviewed successor and destination.
// Extra members participate as release witnesses on dedicated pinned links.
type LeaderRecovery struct {
	Candidate, Target string
	Witness           SelectionDial
}

// RunWorkspaceRecovery owns the retry cycle until a confirmed release or
// cancellation. Open must obtain fresh connections and fresh input queues.
// Never reuse a buffered action from the previous ownership interval.
func (o *Operations) RunWorkspaceRecovery(ctx context.Context, plan LeaderRecovery, open func(context.Context) (net.Conn, PairRun, error)) error {
	if ctx == nil || open == nil || !v1.ValidHex(plan.Candidate, 32) || !v1.ValidHex(plan.Target, 32) || plan.Target == plan.Candidate {
		return v1.ErrInvalid
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(o.root, cancel)
	defer stop()
	delay := 100 * time.Millisecond
	for ctx.Err() == nil {
		o.mu.Lock()
		stopped := o.manualStop || o.switchHold || o.sessionFaulted
		o.mu.Unlock()
		if stopped {
			return v1.ErrDenied
		}
		raw, r, err := open(ctx)
		if err == nil {
			r.Recovery = &plan
			if err = o.RunWorkspacePair(ctx, raw, r); err == nil {
				return nil
			}
		} else if raw != nil {
			raw.Close()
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

// Linux monotonic time can pause during suspend. A wall-clock jump or
// an expired monotonic interval both require a new agreement.
func recoveryFresh(start, now time.Time) bool {
	elapsed := now.Sub(start)
	wall := now.Round(0).Sub(start.Round(0))
	return elapsed >= 0 && elapsed < v1.LeaseTTL && wall >= 0 && wall < v1.LeaseTTL
}

func (o *Operations) recoverWorkspace(ctx context.Context, raw net.Conn, r PairRun, j *appsettings.PairJournal) error {
	plan := *r.Recovery
	s := j.State()
	view, scope, e := s.LeaderView()
	if e != nil {
		return e
	}
	self := s.Document.Local
	leader := self == plan.Candidate
	members := view.Spaces[view.Active].Members
	if _, ok := members[self]; !ok {
		return v1.ErrDenied
	}
	if _, ok := members[plan.Candidate]; !ok {
		return v1.ErrDenied
	}
	if _, ok := members[plan.Target]; !ok {
		return v1.ErrDenied
	}
	if r.Scope != scope || leader != r.Sending || plan.Candidate == plan.Target || r.Layout != nil || r.Handoff != nil || r.Split != nil || r.Withdraw || r.Transfer != nil {
		return v1.ErrDenied
	}
	// The journal lease is held across voting and the complete session.
	// No receiver with unconfirmed OS cleanup can join the barrier.
	link := func(conn net.Conn, p PairRun, id string) (*pairLink, error) {
		if p.Stage != s.Stage || p.Operation != s.Operation || p.Review.Plan != s.CurrentPlan() {
			return nil, v1.ErrStale
		}
		l, err := o.preparePair(ctx, conn, PairRun{selection: true, Review: p.Review, Stage: p.Stage, Operation: p.Operation, Sending: leader, drain: r.drain}, j)
		if err != nil {
			return nil, err
		}
		if l.doc.Local != self || l.doc.Other() != id {
			return nil, v1.ErrDenied
		}
		if s.Selection != nil {
			l.doc, err = view.Project(l.doc)
			if err != nil {
				return nil, err
			}
		}
		return l, l.check()
	}
	other := plan.Candidate
	if leader {
		other = plan.Target
	}
	main, e := link(raw, r, other)
	if e != nil {
		return e
	}
	if (leader || self == plan.Target) && !main.doc.Permissions(plan.Candidate, plan.Target).Input {
		return v1.ErrDenied
	}
	links := map[string]*pairLink{other: main}
	if leader {
		for id := range members {
			if id == self || id == other {
				continue
			}
			if plan.Witness == nil {
				return v1.ErrDenied
			}
			bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
			conn, p, err := plan.Witness(bounded, id)
			cancel()
			if conn == nil || err != nil {
				if conn != nil {
					conn.Close()
				}
				if err != nil {
					return err
				}
				return v1.ErrDenied
			}
			defer conn.Close()
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			defer stop()
			links[id], err = link(conn, p, id)
			if err != nil {
				return err
			}
		}
	}
	started := time.Now()
	for _, l := range links {
		if e = l.raw.SetDeadline(started.Add(v1.LeaseTTL)); e != nil {
			return e
		}
	}
	m := transport.PairDecision{Version: 1, Operation: plan.Target, Source: plan.Candidate, Digest: scope, Floor: s.Floor, Phase: "leader-floor"}
	floor := s.Floor
	for _, l := range links {
		n, err := l.ExchangePair(m, leader)
		if err != nil {
			return err
		}
		floor = max(floor, n)
	}
	if floor >= math.MaxUint64-3 {
		return v1.ErrDenied
	}
	m.Phase = "leader-term"
	if leader {
		m.Floor = floor + 1
	} else {
		m.Floor = 1
	}
	for _, l := range links {
		term, err := l.ExchangePair(m, leader)
		if err != nil {
			return err
		}
		if term <= floor || leader && term != m.Floor {
			return v1.ErrStale
		}
		m.Floor = term
	}
	for _, l := range links {
		if err := l.check(); err != nil {
			return err
		}
	}
	if !recoveryFresh(started, time.Now()) {
		return v1.ErrStale
	}
	if e = j.VoteLeader(appsettings.LeaderVote{Scope: scope, Candidate: plan.Candidate, Target: plan.Target, Term: m.Floor}); e != nil {
		return e
	}
	votes := map[string]uint64{self: m.Floor}
	m.Phase = "leader-vote"
	for id, l := range links {
		if _, e = l.ExchangePair(m, leader); e != nil {
			return e
		}
		votes[id] = m.Floor
	}
	if leader {
		main.recovered, e = v1.RecoverDirect(view, main.doc, s.Floor, m.Floor, votes)
		if e != nil {
			return e
		}
		defer main.recovered.LoseLeader()
	}
	m.Phase = "leader-ready"
	for _, l := range links {
		if e = l.check(); e != nil {
			return e
		}
		if _, e = l.ExchangePair(m, leader); e != nil {
			return e
		}
	}
	last := started
	check := main.check
	main.check = func() error {
		now := time.Now()
		if !recoveryFresh(last, now) {
			return v1.ErrStale
		}
		last = now
		return check()
	}
	if e = main.check(); e != nil {
		return e
	}
	o.mu.Lock()
	o.sessionState = "CONNECTED"
	o.mu.Unlock()
	if !leader {
		if self == plan.Target {
			return main.receive(ctx, r.Port)
		}
		finished := false
		for !finished {
			if e = main.deadline(); e != nil {
				return e
			}
			if e = main.AcceptLeaderPulse(m, func(phase string) error { finished = phase == "leader-end"; return main.check() }); e != nil {
				return e
			}
		}
		return nil
	}
	delete(links, other)
	pulse := func(phase string) error {
		m.Phase = phase
		for _, l := range links {
			if err := l.check(); err != nil {
				return err
			}
			if err := l.deadline(); err != nil {
				return err
			}
			if _, err := l.ExchangePair(m, true); err != nil {
				return err
			}
		}
		return nil
	}
	main.pulse = func() error {
		if err := pulse("leader-pulse"); err != nil {
			return err
		}
		return main.check()
	}
	if e = main.pulse(); e != nil {
		return e
	}
	if e = main.send(ctx, r.Actions); e != nil {
		return e
	}
	return pulse("leader-end")
}
