//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

type swapRound struct {
	proposal  v2.Exchange
	routes    [2]*ledgerRoute // proposed pair, then previous pair
	links     [2]*ledgerLink
	agreement transport.Agreement
	displays  string
	missing   string
}

func (o *Operations) swapPlan(q localapi.CutoverRequest, s appsettings.PairState) (*swapRound, error) {
	a, c, d := *q.Allocation, *q.Group, s.Document
	abort := q.Intent == "rollback"
	if s.CheckExchange(c, a, abort) != nil || s.Stage != q.Stage || s.Operation != q.Operation || s.Plan != q.Review.Plan || d.Displays[q.Review.LocalDisplay].Device != d.Local {
		return nil, v1.ErrStale
	}
	x, e := a.ExchangeFor(c)
	if e != nil {
		return nil, e
	}
	p := &swapRound{proposal: x}
	digest := x.Digest()
	c.Group = x.Before[0].ID
	p.agreement = transport.Agreement{Command: c, Intent: q.Intent, Pair: c.Group, Digest: hex.EncodeToString(digest[:])}
	if q.JointMotion {
		p.agreement.InputBase = jointFeature
	}
	if s.Transition.Command == *q.Group {
		t := s.Transition
		if q.JointMotion != (t.AllocationDigest != "") {
			return nil, v1.ErrStale
		}
		if t.MotionConfirmed() {
			p.agreement.InputBase += t.AllocationDigest
		}
	}
	for i := range p.routes {
		g, index, ok := x.Member(d.Local, i == 0)
		if !ok {
			return nil, v1.ErrDenied
		}
		listener := g.Source == d.Local
		other, role := g.Source, transport.AuthenticatedPeerListener
		if listener {
			other, role = g.Target, transport.AuthenticatedPeerConnector
		}
		r, e := o.pinnedRoute(d.Local, other, role, q.Port+uint16(2*i+index), listener)
		if e != nil {
			return nil, e
		}
		p.routes[i] = r
	}
	r := p.routes[0]
	if r.peer.CertificateSHA256 != q.Review.Peer {
		return nil, v1.ErrDenied
	}
	if !abort {
		input := v1.Permissions{Input: true}
		if q.Review.Send != input || q.Review.Receive != input || !o.rolloutAllows(q.Review.Peer) {
			return nil, v1.ErrDenied
		}
		stage, e := appsettings.ReadStage(o.localAppData)
		if e != nil || stage.Revision != q.Stage || stage.Proposal == nil || stage.Request.Plan != s.Plan {
			return nil, v1.ErrDenied
		}
		latest, _, e := o.importProposal()
		if e != nil || latest.Digest() != s.Plan || !latest.Review[v1.SeedID("device", q.Review.Peer)] {
			return nil, v1.ErrDenied
		}
	}
	p.displays = q.Review.LocalDisplay + q.Review.RemoteDisplay
	if !r.listener {
		p.displays = q.Review.RemoteDisplay + q.Review.LocalDisplay
	}
	return p, nil
}
func (p *swapRound) close() {
	for _, l := range p.links {
		if l != nil {
			l.Close()
		}
	}
}
func (p *swapRound) open(ctx context.Context, o *Operations) error {
	for i, r := range p.routes {
		p.missing = r.peer.CertificateSHA256
		l, e := o.openLedger(ctx, r)
		if e != nil {
			return e
		}
		p.links[i] = l
	}
	return nil
}

// After the new-pair round both endpoints have checked the same proposal.
// The old-pair round brings in the other two votes. Repeat the first round
// so neither new input channel proceeds without its partner's evidence.
func (p *swapRound) agree(ctx context.Context, phase string) error {
	for step, i := range []int{0, 1, 0} {
		r, l := p.routes[i], p.links[i]
		p.missing = r.peer.CertificateSHA256
		if ctx.Err() != nil || r.check() != nil {
			return v1.ErrStale
		}
		a := p.agreement
		a.Phase = phase + []string{"-new", "-old", "-confirm"}[step]
		if i == 0 {
			a.Source = p.displays
		}
		if e := l.SetDeadline(time.Now().Add(4 * time.Second)); e != nil {
			return e
		}
		if e := l.channel.AgreeV3(a, r.listener); e != nil {
			return e
		}
	}
	p.missing = ""
	return nil
}

func (p *swapRound) record(ctx context.Context, j *appsettings.PairJournal, c v2.Command, phase string) error {
	if e := p.agree(ctx, phase); e != nil {
		return e
	}
	t := j.State().Transition
	if t.AllocationDigest != "" && (!t.MotionConfirmed() || p.agreement.InputBase != jointFeature+t.AllocationDigest) {
		return v1.ErrStale
	}
	current := t.Phase
	if phase == current || phase == "released" && current == "committed" {
		return nil
	}
	votes := make(map[string]v2.Vote, 4)
	vote := v2.Vote{Digest: p.proposal.DecisionDigest(t.AllocationDigest), Phase: phase, Released: true}
	for _, g := range p.proposal.Before {
		votes[g.Source], votes[g.Target] = vote, vote
	}
	return j.RecoverExchange(c, phase, votes)
}

func (o *Operations) exchange(ctx context.Context, q localapi.CutoverRequest) (out localapi.CutoverResult) {
	out.Code = "blocked"
	if workspaceRing() != "TEST" || !o.exchangeBusy.CompareAndSwap(false, true) {
		return
	}
	defer o.exchangeBusy.Store(false)
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	s, e := appsettings.ReadPairState(o.localAppData)
	if e != nil {
		return
	}
	p, e := o.swapPlan(q, s)
	if e != nil {
		return
	}
	if s.Transition.AllocationDigest == "pending" && !o.motionRelease.Load().matches(s.Transition) {
		out.Code = "motion_sealed"
		return
	}
	approval := q.Approval
	q.Approval = ""
	b, _ := json.Marshal(q)
	if approval == "" {
		rand.Read(o.exchangeNonce[:])
		o.mu.Lock()
		o.exchangeSession = o.sessionDone
		o.mu.Unlock()
	} else if o.exchangeNonce == [32]byte{} {
		return
	}
	h := sha256.Sum256(append(append(b, s.Digest...), o.exchangeNonce[:]...))
	token := hex.EncodeToString(h[:])
	out.Group = o.groupStatus(s)
	if approval == "" {
		out.Code = "review"
		out.Approval = token
		return
	}
	if approval != token {
		return
	}
	o.exchangeNonce = [32]byte{}
	reviewed := o.exchangeSession
	o.exchangeSession = nil
	o.mu.Lock()
	same := o.sessionDone == reviewed
	o.mu.Unlock()
	if !same {
		return
	}
	out.Code = "peer_unconfirmed"
	defer func() { out.Unconfirmed = p.missing }()
	defer p.close()
	if p.open(ctx, o) != nil || p.agree(ctx, "review") != nil {
		return
	}
	// Never stop an unrelated session that appeared during review.
	o.mu.Lock()
	done := o.sessionDone
	if done != nil {
		live, err := appsettings.ReadPairState(o.localAppData)
		if done != reviewed || err != nil || live.CheckExchange(*q.Group, *q.Allocation, q.Intent == "rollback") != nil || o.sessionStop == nil || o.sessionOutcome == nil || !o.sessionOutcome.nativeWorkspace {
			o.mu.Unlock()
			return
		}
		// The old peer can close as soon as it finishes the review round.
		// ReleaseGroup may already be durable while sessionDone is still
		// waiting for this mutex. Join that same supervisor in either case.
		if live.Outstanding {
			o.sessionStop(errLocalDisconnect)
		}
	}
	o.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return
		}
	}
	var ready chan struct{}
	var admitted bool
	e = o.withWorkspaceDecision(ctx, func(ctx context.Context, j *appsettings.PairJournal) error {
		abort := q.Intent == "rollback"
		if _, e := o.swapPlan(q, j.State()); e != nil {
			return e
		}
		if e := p.prepare(ctx, j, q, o.motionRelease.Load()); e != nil {
			return e
		}
		if abort {
			if e := p.record(ctx, j, *q.Group, "aborted"); e != nil {
				return e
			}
			if e := p.agree(ctx, "abort-saved"); e != nil {
				return e
			}
			out.Code = "rollback_done"
			out.Group = o.groupStatus(j.State())
			return nil
		}
		for _, phase := range []string{"released", "committed"} {
			if e := p.record(ctx, j, *q.Group, phase); e != nil {
				return e
			}
		}
		if e := p.agree(ctx, "commit-saved"); e != nil {
			return e
		}
		p.close()
		ready = make(chan struct{})
		return o.startNativePair(ctx, q, p.routes[0].address, p.routes[0].listener, &out, func() bool { <-ready; return admitted })
	})
	if ready != nil {
		admitted = e == nil
		close(ready)
	}
	if e != nil {
		out.Code = "peer_unconfirmed"
	}
	return
}

// A new TLS connection and a fresh four-party barrier are required even
// after recovery of a durable commit. Never replay a previous input run.
func (s *nativePairSource) nextExchange(ctx context.Context) (agent.Connection, error) {
	j, e := appsettings.OpenPairJournal(s.o.localAppData)
	if e != nil {
		return nil, e
	}
	handed := false
	defer func() {
		if !handed {
			j.Close()
		}
	}()
	state := j.State()
	q := s.q
	p, e := s.o.swapPlan(q, state)
	if e != nil || state.Transition.Command != *q.Group || state.Transition.Phase != "committed" {
		return nil, v1.ErrStale
	}
	defer p.close()
	if e = p.open(ctx, s.o); e != nil {
		return nil, e
	}
	if p.links[0].channel.Peer != s.prepared.peer {
		return nil, v1.ErrDenied
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if e = p.agree(ctx, "ready"); e != nil {
		return nil, e
	}
	if e = j.ReserveExchange(*q.Group, *q.Allocation); e != nil {
		return nil, e
	}
	if e = p.agree(ctx, "armed"); e != nil {
		return nil, errors.Join(e, j.ReleaseGroup(*q.Group))
	}
	conn, e := p.links[0].channel.NativeStrictInput(s.prepared.edge, s.prepared.overlap)
	if e != nil {
		return nil, errors.Join(e, j.ReleaseGroup(*q.Group))
	}
	s.strict = conn
	s.link, s.route = p.links[1], p.routes[1]
	s.route.agreement = p.agreement
	p.links = [2]*ledgerLink{}
	s.journal, s.term, handed = j, state.Floor, true
	return conn, nil
}
