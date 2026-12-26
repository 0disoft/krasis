package residentagent

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"slices"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// PairRun comes exclusively from a local review. No wire message creates it.
// One direction is selected per connection. Both endpoints must select the
// same physical source. A closed Actions stream requests confirmed release.
type PairRun struct {
	V3           *GroupRun
	cycle        *recoveryCycle
	restoredTerm uint64
	Recovery     *LeaderRecovery
	drain        <-chan struct{}
	// Scope is the digest of the currently applied workspace view.
	Scope            string
	selection        bool
	inputV4          bool
	decisionOnly     bool // Joint cutover handshake, never a data session.
	Handoff          *HandoffRun
	Split            *SplitRun
	FreshReplacement bool
	Approval         ReplacementApproval
	Layout           *appsettings.LayoutChange
	Transfer         *PairTransfer
	Review           v1.PairReview
	Operation        string
	Stage            uint64
	Sending          bool
	Withdraw         bool
	Actions          <-chan control.InputAction
	Port             application.InputPort
}

type pairLink struct {
	group                      *GroupRun
	alias                      string
	desktop                    *peerupdate.Manager
	validateJob, beforePublish func() error
	jobOperation               string

	retire    func()
	committed func(uint64)
	recovered *v1.Coordinator
	pulse     func() error
	drain     <-chan struct{}
	prepared  *transport.PreparedInput
	activate  func() (*pairLink, error)
	hop       *HandoffRun
	enter     func(context.Context) error
	transport.WorkspaceChannel
	doc     v1.Document
	journal *appsettings.PairJournal
	check   func() error
	raw     net.Conn
}

// RunWorkspacePair is an opt-in integration entry point, not a g-series
// auto-resume fallback. It takes ownership of the dedicated connection.
func (o *Operations) RunWorkspacePair(ctx context.Context, raw net.Conn, r PairRun) (result error) {
	if raw == nil {
		return v1.ErrInvalid
	}
	defer raw.Close()
	if r.V3 != nil {
		g := *r.V3
		r.V3 = &g
		if !g.Command.Valid() || r.Layout != nil || r.Transfer != nil || r.Split != nil || r.Handoff != nil || r.Recovery != nil || r.Withdraw || r.Actions != nil || r.Sending != (g.Samples != nil) || !r.Sending && !g.Relative && !g.Rect.Valid() {
			return v1.ErrInvalid
		}
	}
	if r.decisionOnly || ctx == nil || o.localAppData == "" || o.credentials == nil || r.Stage == 0 || !v1.ValidHex(r.Operation, 32) ||
		r.Layout == nil && !r.Withdraw && r.Transfer == nil && (r.Sending && (r.Actions == nil && r.Handoff == nil && r.V3 == nil || !r.Review.Send.Input) || !r.Sending && (r.Port == nil || !r.Review.Receive.Input)) {
		return v1.ErrInvalid
	}
	if r.Handoff != nil {
		if r.Split != nil || r.Layout != nil || r.Transfer != nil || r.Withdraw || r.Actions != nil {
			return v1.ErrInvalid
		}
		h, err := r.Handoff.snapshot(r.Sending)
		if err != nil {
			return err
		}
		r.Handoff = h
	}
	if r.Split != nil {
		if r.Layout != nil || r.Withdraw || r.Transfer != nil {
			return v1.ErrInvalid
		}
		split := *r.Split
		split.Plan.Segments = slices.Clone(split.Plan.Segments)
		r.Split = &split
	}
	if r.FreshReplacement && (r.Layout == nil || r.Layout.Replacement.Device == "" || r.Layout.Replacement.GrantOnly) {
		return v1.ErrInvalid
	}
	if r.Layout != nil {
		if r.Transfer != nil || r.Withdraw || r.Sending || r.Port != nil || r.Actions != nil {
			return v1.ErrInvalid
		}
		change := *r.Layout
		r.Layout = &change
	}
	if r.Transfer != nil {
		transfer := *r.Transfer
		if transfer.File != nil {
			file := *transfer.File
			transfer.File = &file
		}
		if transfer.Resume != nil {
			cp := *transfer.Resume
			transfer.Resume = &cp
		}
		r.Transfer = &transfer
		permissions := r.Review.Receive
		if r.Sending {
			permissions = r.Review.Send
		}
		if r.Withdraw || !r.Transfer.allowed(permissions, r.Sending) {
			return v1.ErrDenied
		}
	}
	if r.Transfer != nil && r.Transfer.Independent {
		return o.runWorkspaceJob(ctx, raw, r)
	}
	// Selected handoffs move only the input lease. Independent jobs still
	// validate the same committed scope before admission and publication.
	inputOnly := r.Transfer == nil && r.Layout == nil && !r.Withdraw && r.Recovery == nil && r.Split == nil && (r.Handoff == nil || r.Scope != "")
	o.mu.Lock()
	if o.recoveryLoop != r.cycle || o.workspaceChanging || !inputOnly && len(o.workspaceJobs) > 0 || o.workspacePair || o.sessionDone != nil || o.inputSwitch != nil || o.sessionFaulted || o.updateApplying || !r.Withdraw && (o.manualStop || o.switchHold) || o.desktopChanging || o.maintenancePaused || o.root.Err() != nil {
		o.mu.Unlock()
		return v1.ErrDenied
	}
	ctx, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	outcome := &sessionOutcome{dataOnly: r.Transfer != nil}
	o.workspacePair = true
	o.workspaceInputOnly = inputOnly
	if r.Sending && r.Transfer == nil && !r.Withdraw && r.Layout == nil {
		o.workspaceDrain = make(chan struct{})
		r.drain = o.workspaceDrain
	}
	o.sessionState = "CONNECTING"
	o.sessionDone, o.sessionStop, o.sessionOutcome = done, cancel, outcome
	o.mu.Unlock()
	stopRoot := context.AfterFunc(o.root, func() { cancel(context.Canceled) })
	stopIO := context.AfterFunc(ctx, func() { raw.Close() })
	defer func() {
		stopRoot()
		stopIO()
		cancel(context.Canceled)
		o.mu.Lock()
		outcome.failed = result != nil
		o.workspacePair = false
		o.workspaceInputOnly = false
		o.workspaceDrain = nil
		o.sessionState = ""
		o.sessionStop, o.sessionDone, o.sessionOutcome = nil, nil, nil
		close(done)
		o.mu.Unlock()
	}()
	if o.inputGate != nil && !r.Withdraw {
		release, err := o.inputGate.Admit(ctx, cancel)
		if err != nil {
			return err
		}
		defer release()
	}
	j, err := appsettings.OpenPairJournal(o.localAppData)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, j.Close()) }()
	if r.Recovery != nil {
		return o.recoverWorkspace(ctx, raw, r, j)
	}
	if j.State().Leader != nil {
		return v1.ErrDenied
	}
	link, err := o.preparePair(ctx, raw, r, j)
	if err != nil {
		return err
	}
	if r.Withdraw || r.Layout != nil {
		return nil
	}
	o.mu.Lock()
	if ctx.Err() == nil {
		o.sessionState = "CONNECTED"
	}
	o.mu.Unlock()
	if r.Transfer != nil {
		link.desktop = o.updates
		return link.transfer(ctx, o.localAppData, *r.Transfer, r.Sending)
	}
	if r.Sending {
		if r.Handoff != nil {
			return o.driveHandoff(ctx, r, link)
		}
		return link.send(ctx, r.Actions)
	}
	return link.receive(ctx, r.Port)
}

func (o *Operations) preparePair(ctx context.Context, raw net.Conn, r PairRun, j *appsettings.PairJournal) (*pairLink, error) {
	return o.openPair(ctx, raw, r, j, j.State(), nil)
}

// A speculative open uses only a snapshot. The live journal belongs to
// the session goroutine and cannot be accessed until activation.
func (o *Operations) openPair(ctx context.Context, raw net.Conn, r PairRun, j *appsettings.PairJournal, state appsettings.PairState, candidate context.Context) (*pairLink, error) {
	if state.Modern() && r.V3 == nil {
		return nil, v1.ErrDenied
	}
	if r.V3 != nil && !r.decisionOnly {
		if err := state.CheckChange("session", r.V3.Command); err != nil {
			return nil, err
		}
	}
	// The identity store takes a nonblocking exclusive lock. Serialize local
	// lookups, including a cold fallback, but allow overlapping TLS handshakes.
	var releaseLookup func()
	if h := r.Handoff; h != nil && h.PrepareCandidates && r.Sending {
		lookupCtx := ctx
		if candidate != nil {
			lookupCtx = candidate
		}
		select {
		case <-lookupCtx.Done():
			return nil, lookupCtx.Err()
		case h.lookup <- struct{}{}:
			releaseLookup = func() { <-h.lookup }
		}
	}
	defer func() {
		if releaseLookup != nil {
			releaseLookup()
		}
	}()
	store, ok := o.trust.(*truststore.Store)
	if !ok {
		return nil, v1.ErrDenied
	}
	p, peers, err := o.importProposal()
	if err != nil {
		return nil, err
	}
	var alias string
	var remote transport.AuthenticatedPeerContext
	for _, candidate := range peers {
		if candidate.Fingerprint == r.Review.Peer && candidate.RevokedAt == nil {
			alias = candidate.Alias
			remote = transport.AuthenticatedPeerContext{Role: candidate.Role, CertificateSHA256: candidate.Fingerprint}
		}
	}
	anchor, err := store.PeerKeyAnchor(remote, time.Now())
	if err != nil {
		return nil, err
	}
	monitor, err := store.NewPeerPolicyMonitor(remote, time.Now())
	if err != nil {
		return nil, err
	}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.Sending || r.Withdraw || r.Transfer != nil || r.Layout != nil {
			return monitor.CheckAnchor(time.Now(), nil)
		}
		allowed, err := monitor.InboundControlAllowed(remote, time.Now())
		if err != nil {
			return err
		}
		if !allowed {
			return v1.ErrDenied
		}
		return nil
	}
	listener := remote.Role == transport.AuthenticatedPeerConnector
	role := transport.AuthenticatedPeerConnector
	if listener {
		role = transport.AuthenticatedPeerListener
	}
	if err := o.workspaceIdentity.LockContext(ctx); err != nil {
		return nil, err
	}
	cert, err := o.credentials.OpenTransport(role, time.Now())
	o.workspaceIdentity.Unlock()
	if err != nil {
		return nil, err
	}
	local, err := transport.AuthenticatedPeerFromCertificate(cert.Leaf)
	if err != nil {
		return nil, err
	}
	myKey, err := transport.ProductKeyFingerprint(cert.Leaf)
	if err != nil {
		return nil, err
	}
	theirKey, err := transport.ProductKeyFingerprint(anchor)
	if err != nil {
		return nil, err
	}
	// Withdrawal evaluates the last reviewed layout. A later display or
	// preference change must not strand a committed pair. The live peer
	// still has to authenticate against the current trust store above.
	if r.Withdraw {
		staged, e := appsettings.ReadStage(o.localAppData)
		if e != nil {
			return nil, e
		}
		if staged.Proposal == nil {
			return nil, v1.ErrStale
		}
		p = *staged.Proposal
	}
	var d v1.Document
	if !r.selection {
		if state.Selection != nil {
			active, e := state.Selection.Current()
			if e != nil {
				return nil, e
			}
			scope, e := active.HandoffDigest()
			if e != nil || r.Scope != scope || r.Layout != nil || r.Withdraw || !r.matchesSelection(active, state.Document.Local) || state.Operation != r.Operation || state.Stage != r.Stage || state.CurrentPlan() != r.Review.Plan {
				return nil, v1.ErrDenied
			}
		} else if r.Scope != "" {
			return nil, v1.ErrDenied
		}
	}
	stagePlan := r.Review.Plan
	fresh := r.FreshReplacement && state.Stage == 0
	if fresh {
		if r.Approval.Confirmed == "" || r.Layout.Replacement.NewPin != local.CertificateSHA256 || r.Layout.Replacement.NewRole != v1.SeedID("role", myKey) {
			return nil, v1.ErrDenied
		}
	} else if state.ReviewedPlan != "" && (!state.Retired || r.Withdraw) || r.Layout != nil && r.Layout.Replacement != (v1.Replacement{}) {
		stagePlan = state.Plan
		d, err = reviewedPair(state, r, myKey, theirKey, local.CertificateSHA256, peers)
	} else {
		d, err = p.PairDocument(r.Review, local.CertificateSHA256, myKey, theirKey)
		if err == nil && !(state.Stage != 0 && d.Active != state.Document.Active && (r.selection || state.Selection != nil || (r.Split != nil || r.Handoff != nil) && r.Sending)) {
			d, err = activePairDocument(state, d, r)
		}
	}
	if err != nil {
		return nil, err
	}
	validate := func() error {
		if err := check(); err != nil {
			return err
		}
		s, err := appsettings.ReadStage(o.localAppData)
		if err != nil {
			return err
		}
		if s.Proposal == nil || s.Revision != r.Stage || s.Request.Plan != stagePlan {
			return v1.ErrStale
		}
		if r.Withdraw {
			return nil
		}
		latest, _, err := o.importProposal()
		if err != nil {
			return err
		}
		if latest.Digest() != r.Review.Plan {
			return v1.ErrStale
		}
		// A manual disconnect must keep input stopped. Explicit approval
		// may still exchange the decision without opening an input stream.
		if r.decisionOnly {
			return nil
		}
		resume, err := appsettings.LoadResume(o.localAppData)
		if err != nil {
			return err
		}
		if resume.ManualStop {
			return v1.ErrDenied
		}
		return nil
	}
	if err = validate(); err != nil {
		return nil, err
	}
	if releaseLookup != nil {
		releaseLookup()
		releaseLookup = nil
	}
	if err = raw.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return nil, err
	}
	open := transport.OpenPinnedWorkspace
	if r.inputV4 && r.decisionOnly && r.V3 != nil {
		open = transport.OpenPinnedWorkspaceV4
	} else if r.V3 != nil {
		open = transport.OpenPinnedWorkspaceV3
	}
	ch, err := open(ctx, raw, func() (tls.Certificate, error) { return cert, nil }, anchor, listener, check)
	if err != nil {
		return nil, err
	}
	if ch.Peer != remote {
		return nil, v1.ErrDenied
	}
	base := &pairLink{alias: alias, drain: r.drain, WorkspaceChannel: ch, doc: d, journal: j, check: check, raw: raw}
	if r.decisionOnly {
		base.check = validate
		return base, nil
	}
	if r.V3 != nil {
		src := d.Local
		if !r.Sending {
			src = d.Other()
		}
		a := transport.Agreement{Command: r.V3.Command, Intent: "session", Phase: "prepare", Pair: r.Operation, Digest: state.Digest, Source: src, Relative: r.V3.Relative}
		if err = ch.AgreeV3(a, listener); err != nil {
			return nil, err
		}
		if err = validate(); err != nil {
			return nil, err
		}
		base.group = r.V3
		return base, nil
	}
	if r.selection {
		return base, nil
	}
	if state.Selection != nil {
		active, e := state.Selection.Current()
		if e != nil {
			return nil, e
		}
		d, e = active.Project(d)
		if e != nil {
			return nil, e
		}
		src, dst := d.Local, d.Other()
		if !r.Sending {
			src, dst = dst, src
		}
		p := d.Permissions(src, dst)
		if r.Transfer == nil && !p.Input || r.Transfer != nil && !r.Transfer.allowed(p, r.Sending) {
			return nil, v1.ErrDenied
		}
		base.doc = d
	}
	if candidate != nil {
		base.activate = func() (*pairLink, error) {
			if err := validate(); err != nil {
				return nil, err
			}
			return r.Handoff.link(listener, d, r, base, validate)
		}
		return base, nil
	}
	if r.Handoff != nil {
		return r.Handoff.link(listener, d, r, base, validate)
	}
	if r.Split != nil {
		return r.Split.link(ch, listener, d, r, j, base, validate)
	}
	if r.FreshReplacement {
		if err = exchangeReplacementSeed(ch, j, state, r, fresh); err != nil {
			return nil, err
		}
		if fresh {
			if _, err = reviewedPair(j.State(), r, myKey, theirKey, local.CertificateSHA256, peers); err != nil {
				return nil, err
			}
		}
	}
	if r.Layout != nil {
		return nil, agreeLayout(ch, listener, j, *r.Layout, r.Review.Plan, validate)
	}
	if r.Withdraw {
		state := j.State()
		digest, e := d.PairDigest()
		if e != nil || state.Operation != r.Operation || state.Stage != r.Stage || state.Digest != digest || state.CurrentPlan() != r.Review.Plan || state.Outstanding {
			return nil, v1.ErrDenied
		}
		m := transport.PairDecision{Version: 1, Phase: "withdraw", Operation: r.Operation, Digest: digest, Floor: state.Floor}
		if _, e = ch.ExchangePair(m, listener); e != nil {
			return nil, e
		}
		if !state.Retired {
			if e = j.Retire(r.Operation, r.Stage); e != nil {
				return nil, e
			}
		}
		return nil, nil
	}
	digest, err := d.PairDigest()
	if err != nil {
		return nil, err
	}
	m := transport.PairDecision{Version: 1, Phase: "review", Operation: r.Operation, Digest: digest, Floor: 1, Source: d.Local}
	if state.Selection != nil {
		m.Operation = v1.SeedID("scope", r.Operation+r.Scope)
	}
	if !r.Sending {
		m.Source = d.Other()
	}
	if r.Transfer != nil && r.Transfer.Independent {
		return base.reviewJob(o.localAppData, state, r, m, listener, validate)
	}
	return base.commitReview(state, r, m, listener, validate)
}

func (base *pairLink) commitReview(state appsettings.PairState, r PairRun, m transport.PairDecision, listener bool, validate func() error) (*pairLink, error) {
	j := base.journal
	if r.Transfer != nil {
		m.Phase = "review-object"
		if r.Transfer.File != nil {
			m.Phase = "review-file-v1"
		}
	}
	if _, err := base.ExchangePair(m, listener); err != nil {
		return nil, err
	}
	if err := validate(); err != nil {
		return nil, err
	}
	if state.Selection == nil {
		if err := j.Prepare(r.Operation, r.Review.Plan, r.Stage, base.doc); err != nil {
			return nil, err
		}
	}
	m.Phase, m.Floor = "prepare", j.State().Floor
	floor, err := base.ExchangePair(m, listener)
	if err != nil {
		return nil, err
	}
	if err := validate(); err != nil {
		return nil, err
	}
	localDigest := m.Digest
	if state.Selection != nil {
		localDigest = state.Digest
	}
	if err := j.CommitForPeer(localDigest, floor, base.doc.Other()); err != nil {
		return nil, err
	}
	m.Phase, m.Floor = "committed", floor
	if _, err := base.ExchangePair(m, listener); err != nil {
		return nil, err
	}
	if err := validate(); err != nil {
		return nil, err
	}
	return base, nil
}

func (l *pairLink) control(kind string, b v1.Binding) error {
	f, err := (transport.WorkspaceControl{Version: 4, Kind: kind, Binding: b}).Frame()
	if err != nil {
		return err
	}
	return l.Writer.WriteFrame(f)
}
func (l *pairLink) expect(kind string, b v1.Binding) (transport.Frame, error) {
	f, err := l.Reader.ReadFrame()
	if err != nil {
		return f, err
	}
	m, err := transport.DecodeWorkspaceControl(f)
	if err != nil || m.Kind != kind || m.Binding != b {
		return f, v1.ErrDenied
	}
	return f, nil
}
func (l *pairLink) deadline() error { return l.raw.SetDeadline(time.Now().Add(v1.LeaseTTL)) }
func (l *pairLink) send(ctx context.Context, actions <-chan control.InputAction) error {
	var events <-chan HandoffEvent
	route := v1.SeedID("route", l.doc.Active+l.doc.Local)
	floor := l.journal.State().Floor
	c := l.recovered
	var err error
	if l.hop != nil {
		events, route, c = l.hop.Events, l.hop.Route, l.hop.owner
		if c != nil {
			err = c.AdvanceFloor(floor)
		}
	}
	if c == nil {
		c, err = v1.NewCoordinator(l.doc, floor)
	}
	if l.hop != nil {
		l.hop.owner = c
	}
	if err != nil {
		return err
	}
	b, err := c.Prepare(route, time.Now())
	if err != nil {
		return err
	}
	if err = l.deadline(); err != nil {
		return err
	}
	prepared, err := l.prepareCodec(b)
	if err != nil {
		return err
	}
	if l.hop != nil && l.hop.ConfirmEdges {
		if !l.hop.validEntry(b, l.hop.previous) {
			return v1.ErrDenied
		}
		err = l.Writer.WriteFrame((edgeMessage{"edge-prepare", b, l.hop.previous}).frame())
		l.hop.previous = edgeReceipt{}
	} else {
		err = l.control("prepare", b)
	}
	if err != nil {
		return err
	}
	if _, err = l.expect("ready", b); err != nil {
		return err
	}
	if err = l.check(); err != nil {
		return err
	}
	// Reject expired reservations before recording an outstanding lease.
	// The wire commit still follows successful durable reservation.
	if err = c.Commit(b, time.Now(), true, true); err != nil {
		return err
	}
	l.hop.mark(LeaseCommitted, time.Time{})
	if err = l.reserve(b.Term, true); err != nil {
		c.Release(true)
		return err
	}
	if err = l.control("commit", b); err != nil {
		return err
	}
	if l.hop != nil {
		f, e := l.Reader.ReadFrame()
		if e != nil {
			return e
		}
		m, e := transport.DecodeWorkspaceControl(f)
		if e != nil || m.Binding != b {
			return v1.ErrDenied
		}
		if m.Kind == "released" {
			return errors.Join(v1.ErrDenied, l.releaseGroup(b.Term))
		}
		if m.Kind != "entered" {
			return v1.ErrDenied
		}
	}
	if l.committed != nil {
		l.committed(b.Term)
	}
	codec, err := prepared.AfterCommit(b, l.Peer)
	if err != nil {
		return err
	}
	var choices <-chan destinationRequest
	if l.hop != nil && l.journal.State().Selection != nil {
		picker := l.hop.destinations(b.Target, l.alias)
		defer l.hop.ops.closePicker(picker)
		choices = picker.requests
	}
	ticker := time.NewTicker(v1.LeaseTTL / 3)
	defer ticker.Stop()
	var samples <-chan transport.Sample
	var stream *transport.CursorStream
	if l.group != nil {
		samples = l.group.Samples
		stream = l.cursorStream(b)
	}
	var seq uint64
	var pending chan HandoffEvent
	for {
		if err = l.deadline(); err != nil {
			return err
		}
		source, switches := events, choices
		if l.hop != nil && len(l.hop.backlog) > 0 {
			switches = nil
			if pending == nil {
				pending = make(chan HandoffEvent, 1)
			}
			if len(pending) == 0 {
				pending <- l.hop.backlog[0]
			}
			source = pending
		}
		var sample transport.Sample
		var a control.InputAction
		var ok bool
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err = l.check(); err != nil {
				return err
			}
			if l.pulse != nil {
				if err = l.pulse(); err != nil {
					return err
				}
			}
			if err = c.Renew(b, time.Now()); err != nil {
				return err
			}
			if err = l.control("renew", b); err != nil {
				return err
			}
			continue
		case <-l.drain:
			// The normal release path below must still receive the authenticated
			// peer's confirmation before the journal lock can be handed over.
		case choice := <-switches:
			if choice.ctx.Err() != nil {
				continue
			}
			select {
			case <-l.drain:
			default:
				l.hop.next = choice.event
				l.hop.arrival = choice.entered
			}
		case sample, ok = <-samples:
		case a, ok = <-actions:
		case ev, open := <-source:
			if source != events {
				l.hop.backlog = l.hop.backlog[1:]
			} else if open {
				ev = l.hop.collapse(ev)
			}
			if open && ev.Candidates != nil {
				if err = l.check(); err != nil {
					return err
				}
				l.hop.hints(ctx, l, b, ev.Candidates)
				continue
			}
			if open && ev.Route == "" {
				a, ok = ev.Action, true
				if l.hop.suppress(a) {
					continue
				}
			} else if open {
				l.hop.mark(BoundaryObserved, ev.ObservedAt)
				l.hop.next = ev
			}
		}
		if !ok {
			if l.retire != nil {
				l.retire()
			}
			if l.hop != nil && l.hop.ConfirmEdges && l.hop.next.Route != "" {
				return l.closeEdge(b, seq)
			}
			if err = l.control("release", b); err != nil {
				return err
			}
			if _, err = l.expect("released", b); err != nil {
				return err
			}
			if err = l.releaseGroup(b.Term); err != nil {
				return err
			}
			if l.hop != nil {
				return l.hop.selectCandidate(b)
			}
			c.Release(true)
			return nil
		}
		if err = l.check(); err != nil {
			return err
		}
		seq++
		if err = c.Accept(b, seq, time.Now()); err != nil {
			return err
		}
		if stream != nil {
			f, p, e := stream.Encode(sample)
			if e != nil {
				return e
			}
			if e = l.Writer.WriteFrame(f); e != nil {
				return e
			}
			ack, e := l.Reader.ReadFrame()
			if e != nil {
				return e
			}
			if e = p.CheckReceipt(ack); e != nil {
				return e
			}
			continue
		}
		f, err := codec.Encode(seq, a)
		if err != nil {
			return err
		}
		if err = l.Writer.WriteFrame(f); err != nil {
			return err
		}
	}
}

func (l *pairLink) receive(ctx context.Context, port application.InputPort) (result error) {
	floor := l.journal.State().Floor
	rx, err := peer.NewWorkspaceReceiver(port, floor)
	if err != nil {
		return err
	}
	if err = l.deadline(); err != nil {
		return err
	}
	f, err := l.Reader.ReadFrame()
	if err != nil {
		return err
	}
	if l.hop != nil && l.hop.ConfirmEdges {
		msg, ok := readEdge(f, "edge-prepare")
		if !ok || !l.hop.validEntry(msg.Binding, msg.Edge) {
			return v1.ErrDenied
		}
		f, err = (transport.WorkspaceControl{Version: 4, Kind: "prepare", Binding: msg.Binding}).Frame()
		if err != nil {
			return err
		}
	}
	m, err := transport.DecodeWorkspaceControl(f)
	if err != nil || m.Kind != "prepare" {
		return v1.ErrDenied
	}
	b := m.Binding
	d := l.doc
	source := d.Displays[d.Spaces[d.Active].Routes[b.Route].From.Display].Device
	if l.hop != nil {
		if b.Route != l.hop.Route {
			return v1.ErrDenied
		}
		source = l.hop.Source
	}
	if b.Workspace != d.Active || b.Revision != d.Revision || b.Term != floor+1 || b.Source != source ||
		b.Target != d.Local || d.Devices[source].Key != l.Peer.CertificateSHA256 || !d.AllowsInput(source, d.Local, b.Grant) {
		return v1.ErrDenied
	}
	if err = l.check(); err != nil {
		return err
	}
	prepared, err := l.prepareCodec(b)
	if err != nil {
		return err
	}
	if err = l.control("ready", b); err != nil {
		return err
	}
	commit, err := l.expect("commit", b)
	if err != nil {
		return err
	}
	if err = l.check(); err != nil {
		return err
	}
	if err = l.reserve(b.Term, false); err != nil {
		return err
	}
	var edge *edgeReceipt
	var eligible bool
	released := false
	cleanup := func() error {
		if released {
			return nil
		}
		if l.retire != nil {
			l.retire()
		}
		if edge != nil {
			var e error
			eligible, e = rx.StopAtBoundary(b, edge.Delivered, edge.OmittedEnd > edge.Delivered)
			if e != nil {
				return e
			}
		} else if e := rx.Stop(); e != nil {
			return e
		}
		if e := l.releaseGroup(b.Term); e != nil {
			return e
		}
		released = true
		return nil
	}
	defer func() { result = errors.Join(result, cleanup()) }()
	if err = rx.StartPrepared(d, l.Peer, b, commit, prepared); err != nil {
		return err
	}
	if l.enter != nil {
		if err = l.check(); err != nil {
			return err
		}
		bounded, cancel := context.WithTimeout(ctx, v1.LeaseTTL)
		err = errors.Join(l.enter(bounded), bounded.Err())
		cancel()
		if err != nil {
			if l.hop != nil {
				if e := cleanup(); e != nil {
					return errors.Join(err, e)
				}
				return errors.Join(err, l.control("released", b))
			}
			return err
		}
	}
	if l.hop != nil {
		if err = l.control("entered", b); err != nil {
			return err
		}
	}
	if l.committed != nil {
		l.committed(b.Term)
	}
	var stream *transport.CursorStream
	if l.group != nil {
		stream = l.cursorStream(b)
	}
	first := l.hop != nil && l.hop.Timing != nil
	for {
		if err = l.deadline(); err != nil {
			return err
		}
		f, err = l.Reader.ReadFrame()
		if err != nil {
			return err
		}
		if err = l.check(); err != nil {
			return err
		}
		if f.Kind == transport.MessageInput {
			if stream != nil {
				ack, e := rx.DeliverV3(ctx, b, f, stream, l.group.Rect)
				if len(ack.Payload) > 0 {
					e = errors.Join(e, l.Writer.WriteFrame(ack))
				}
				if e != nil {
					return e
				}
				continue
			}
			if err = rx.Deliver(ctx, b, f); err != nil {
				return err
			}
			if first {
				l.hop.mark(InputDelivered, time.Time{})
				first = false
			}
			continue
		}
		if l.hop != nil && l.hop.ConfirmEdges {
			if msg, ok := readEdge(f, "edge-end"); ok && msg.Binding == b && msg.Edge.Previous == b {
				valid := l.verifyExit(ctx, msg.Edge)
				edge = &msg.Edge
				if err = cleanup(); err != nil {
					return err
				}
				if !valid || !eligible {
					return l.control("released", b)
				}
				msg.Phase = "edge-released"
				return l.Writer.WriteFrame(msg.frame())
			}
		}
		m, err = transport.DecodeWorkspaceControl(f)
		if err != nil || m.Binding != b {
			return v1.ErrDenied
		}
		switch m.Kind {
		case "renew":
			if err = rx.Renew(b); err != nil {
				return err
			}
		case "release":
			if err = cleanup(); err != nil {
				return err
			}
			return l.control("released", b)
		default:
			return v1.ErrDenied
		}
	}
}
