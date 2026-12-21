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
	if r.cycle != nil && (!r.cycle.matches(s, scope) || !r.cycle.allowed(o) || !r.cycle.ready()) {
		return v1.ErrStale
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
				o.recoveryStatus(r.cycle, "network", view.Devices[id].Key)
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
				o.recoveryStatus(r.cycle, "network", view.Devices[id].Key)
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
	for id, l := range links {
		n, err := l.ExchangePair(m, leader)
		if err != nil {
			o.recoveryStatus(r.cycle, "network", view.Devices[id].Key)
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
	for id, l := range links {
		term, err := l.ExchangePair(m, leader)
		if err != nil {
			o.recoveryStatus(r.cycle, "network", view.Devices[id].Key)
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
	if r.cycle != nil && (!r.cycle.allowed(o) || !r.cycle.ready() || ctx.Err() != nil) {
		return v1.ErrDenied
	}
	if e = j.VoteLeader(appsettings.LeaderVote{Scope: scope, Candidate: plan.Candidate, Target: plan.Target, Term: m.Floor}); e != nil {
		return e
	}
	if r.cycle != nil {
		r.cycle.voted = true
	}
	votes := map[string]uint64{self: m.Floor}
	m.Phase = "leader-vote"
	for id, l := range links {
		if _, e = l.ExchangePair(m, leader); e != nil {
			o.recoveryStatus(r.cycle, "network", view.Devices[id].Key)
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
	for id, l := range links {
		if e = l.check(); e != nil {
			return e
		}
		if _, e = l.ExchangePair(m, leader); e != nil {
			o.recoveryStatus(r.cycle, "network", view.Devices[id].Key)
			return e
		}
	}
	last := started
	check := main.check
	main.check = func() error {
		now := time.Now()
		if r.cycle != nil && !r.cycle.ready() {
			o.recoveryStatus(r.cycle, "permission", "")
			return v1.ErrDenied
		}
		if !recoveryFresh(last, now) {
			return v1.ErrStale
		}
		last = now
		return check()
	}
	if e = main.check(); e != nil {
		return e
	}
	main.committed = func(term uint64) {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.sessionState = "CONNECTED"
		if c := r.cycle; c != nil {
			c.phase, c.missing = "active", ""
			c.peer = r.Review.Peer
			c.term = term
			c.live, c.end = context.WithCancel(ctx)
			close(c.available)
		}
	}
	if r.cycle != nil {
		main.retire = func() { o.endRecoveryLease(r.cycle) }
		defer main.retire()
	}
	if !leader {
		if self == plan.Target {
			return main.receive(ctx, r.Port)
		}
		o.recoveryStatus(r.cycle, "witness", "")
		o.mu.Lock()
		o.sessionState = "CONNECTED"
		o.mu.Unlock()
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
		for id, l := range links {
			if err := l.check(); err != nil {
				return err
			}
			if err := l.deadline(); err != nil {
				return err
			}
			if _, err := l.ExchangePair(m, true); err != nil {
				o.recoveryStatus(r.cycle, "network", view.Devices[id].Key)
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
