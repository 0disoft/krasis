//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/wininput"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// This first native mode needs two reciprocal grants for one display pair.
// It never authorizes handoff to a third device or a layout under review.
func nativeCommitted(s appsettings.PairState, q localapi.CutoverRequest) bool {
	intent := "session"
	if q.InputV4() {
		intent = q.Intent
	}
	if s.Modern() != (q.Group != nil) || q.Group != nil && (!q.GroupSession() || s.CheckChange(intent, *q.Group) != nil) {
		return false
	}
	d, r := s.Document, q.Review
	remote := d.Other()
	return s.Committed && !s.Retired && !s.Outstanding && s.Pending == nil && s.Selection == nil && s.Leader == nil && s.Split.Digest == "" && s.ReviewedPlan == "" &&
		s.Operation == q.Operation && s.Stage == q.Stage && s.Plan == r.Plan && d.Revision == q.Revision &&
		d.Devices[remote].Key == r.Peer && d.Displays[r.LocalDisplay].Device == d.Local && d.Displays[r.RemoteDisplay].Device == remote &&
		r.Send.Input && r.Receive.Input && d.Permissions(d.Local, remote) == r.Send && d.Permissions(remote, d.Local) == r.Receive
}

func (o *Operations) startNativePair(ctx context.Context, q localapi.CutoverRequest, address string, listener bool, result *localapi.CutoverResult, admitted func() bool) error {
	record, ok := o.updatePeer(q.Review.Peer)
	if !ok || !record.AllowInboundControl {
		return v1.ErrDenied
	}
	req := localapi.OperationRequest{PeerAlias: record.Alias, Fingerprint: q.Review.Peer}
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.workspacePair || o.sessionDone != nil || o.inputSwitch != nil || o.desktopChanging || o.maintenancePaused || ctx.Err() != nil || o.root.Err() != nil ||
		o.sessionAdmissionLocked(ctx, req) != "" || o.checkConnectionLocked(ctx, req, false) != "" {
		return v1.ErrDenied
	}
	factory := func(p *productConnection) (nativeWorkspaceSource, error) {
		if !admitted() {
			return nil, v1.ErrDenied
		}
		s, e := appsettings.ReadPairState(o.localAppData)
		if e != nil || !q.Exchange() && !nativeCommitted(s, q) || p.peer.CertificateSHA256 != q.Review.Peer || listener != (p.peer.Role == transport.AuthenticatedPeerConnector) {
			return nil, v1.ErrStale
		}
		if q.Exchange() {
			return &nativePairSource{o: o, q: q, address: address, listener: listener, prepared: *p}, nil
		}
		d := s.Document
		route := d.Spaces[d.Active].Routes[v1.SeedID("route", d.Active+d.Local)]
		if d.Revision > 1 {
			p.edge = route.From.Edge
			p.overlap = control.EdgeOverlap{Local: route.From.Span, Remote: route.To.Span}
		}
		span := p.overlap
		if !span.Enabled() {
			span.Local = control.EdgeSpan{Start: 2, End: 98}
			span.Remote = span.Local
		}
		if route.From.Edge != p.edge || route.From.Span != span.Local || route.To.Span != span.Remote || route.Rearm != p.profile.Rearm() {
			return nil, v1.ErrStale
		}
		return &nativePairSource{o: o, q: q, address: address, listener: listener, prepared: *p}, nil
	}
	o.launchSessionLocked(req, nil, nil, factory)
	result.Code = "input_starting"
	return nil
}

type nativePairSource struct {
	strict         *transport.PeerConnection
	pause          *transport.MotionPause
	addressSession *transport.PeerConnection
	creditReceiver *transport.PeerConnection
	releaseLane    *releaseLane
	replace        bool
	spent          bool
	route          *ledgerRoute
	link           *ledgerLink
	resume         *wininput.EntryCheckpoint
	o              *Operations
	q              localapi.CutoverRequest
	address        string
	listener       bool
	prepared       productConnection
	journal        *appsettings.PairJournal
	term           uint64
}

// Only v3 groups use the guarded X11 backend. Legacy rehearsals keep
// their original platform restrictions.
func (s *nativePairSource) allowsX11() bool { return s.q.Group != nil }

func (s *nativePairSource) Next(parent context.Context) (agent.Connection, error) {
	if s.journal != nil {
		return nil, agent.ErrRecoveryUnverified
	}
	// Let the supervisor classify the original failure and verify cleanup
	// before ending its retry loop. A fixed allocation cannot mint a new term.
	if s.spent {
		s.o.mu.Lock()
		stop := s.o.sessionStop
		s.o.mu.Unlock()
		if stop != nil {
			stop(context.Canceled)
		}
		return nil, v1.ErrStale
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if s.q.Exchange() {
		s.spent = true // A failed start needs fresh interactive approval.
		return s.nextExchange(ctx)
	}
	raw, e := cutoverSocket(ctx, s.address, s.listener)
	if e != nil {
		return nil, e
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	handed := false
	defer func() {
		if !handed {
			raw.Close()
		}
	}()
	j, e := appsettings.OpenPairJournal(s.o.localAppData)
	if e != nil {
		return nil, e
	}
	defer func() {
		if !handed {
			j.Close()
		}
	}()
	state := j.State()
	q := s.q
	if !nativeCommitted(state, q) {
		return nil, v1.ErrStale
	}
	run := PairRun{inputV4: q.InputV4(), Review: q.Review, Operation: q.Operation, Stage: q.Stage, decisionOnly: true}
	if q.Group != nil {
		run.V3 = &GroupRun{Command: *q.Group, Relative: true}
	}
	link, e := s.o.preparePair(ctx, raw, run, j)
	if e != nil {
		return nil, e
	}
	if link.Peer != s.prepared.peer {
		return nil, v1.ErrDenied
	}
	digest, e := link.doc.PairDigest()
	if e != nil || digest != state.Digest {
		return nil, v1.ErrStale
	}
	source := link.doc.Local
	if !s.listener {
		source = link.doc.Other()
	}
	if q.Group != nil {
		a := transport.Agreement{Command: *q.Group, Intent: "native-strict", Phase: "review", Pair: q.Operation, Digest: digest, Source: source, Relative: true}
		if q.ConfirmedSession() || q.InputV4() {
			a.Intent = q.Intent
		}
		if q.Allocation != nil {
			s.route, e = s.o.ledgerRoute(q, state.Document, s.listener)
			if e != nil {
				return nil, e
			}
			a.Intent = "multi-group"
			sum := sha256.Sum256([]byte(digest + s.route.agreement.Digest))
			a.Digest = hex.EncodeToString(sum[:])
		}
		if e = link.AgreeInput(a, s.listener, q.InputV4()); e != nil {
			return nil, e
		}
		if e = link.check(); e != nil {
			return nil, e
		}
		if q.Allocation != nil {
			e = j.ReserveAllocation(*q.Group, s.listener, *q.Allocation)
		} else {
			if q.InputV4() {
				e = j.ReserveInputV4(*q.Group, s.listener)
			} else {
				e = j.ReserveGroup(*q.Group, s.listener)
			}
		}
		if e != nil {
			return nil, e
		}
		s.spent = s.route != nil
		a.Phase = "reserved"
		if e = link.AgreeInput(a, s.listener, q.InputV4()); e == nil {
			e = link.check()
		}
		if e == nil && s.route != nil && !s.route.primary {
			s.link, e = s.joinLedger(ctx)
			if e == nil {
				a.Phase = "joined"
				e = link.AgreeInput(a, s.listener, q.InputV4())
			}
			if e == nil {
				e = link.check()
			}
		}
		var conn *transport.PeerConnection
		if e == nil {
			open := link.NativeStrictInput
			if q.ConfirmedSession() {
				open = link.NativeConfirmedInput
			}
			if q.InputV4() {
				conn, e = s.openInputV4(ctx, link, run, j, a)
			} else {
				conn, e = open(s.prepared.edge, s.prepared.overlap)
			}
		}
		if e != nil {
			if s.link != nil {
				s.link.Close()
				s.link = nil
			}
			return nil, errors.Join(e, j.ReleaseGroup(*q.Group))
		}
		if q.Allocation != nil {
			s.strict = conn
		}
		s.journal, s.term, handed = j, state.Floor+1, true
		return conn, nil
	}
	m := transport.PairDecision{Version: 1, Phase: "native-floor-v1", Operation: q.Operation, Digest: digest, Source: source, Floor: state.Floor}
	floor, e := link.ExchangePair(m, s.listener)
	if e != nil {
		return nil, e
	}
	if e = link.check(); e != nil {
		return nil, e
	}
	if e = j.Commit(digest, floor); e != nil {
		return nil, e
	}
	// Both directions can receive. A crash must fence both ends until
	// release has been established locally, regardless of current focus.
	if e = j.Reserve(floor+1, false); e != nil {
		return nil, e
	}
	m.Phase, m.Floor = "native-ready-v1", floor+1
	if _, e = link.ExchangePair(m, s.listener); e == nil {
		e = link.check()
	}
	var conn *transport.PeerConnection
	if e == nil {
		conn, e = link.NativeInput(s.prepared.edge, s.prepared.overlap)
	}
	if e != nil {
		// No native hook has received this connection.
		return nil, errors.Join(e, j.Released(m.Floor))
	}
	s.journal, s.term, handed = j, m.Floor, true
	return conn, nil
}

func (s *nativePairSource) wrap(run agent.SessionRunner) agent.SessionRunner {
	return func(ctx context.Context, c agent.Config, d agent.Dependencies) (agent.Result, error) {
		if s.journal == nil {
			return agent.Result{}, agent.ErrRecoveryUnverified
		}
		skip := s.q.Intent == "skip-positions"
		var checkpoint wininput.EntryCheckpoint
		// A non-nil policy disables legacy delta merging on both ends.
		if s.q.Group != nil {
			c.Positions = &peer.PositionPolicy{}
		}
		if s.q.ConfirmedSession() || s.replace {
			stop, e := beginConfirmation(d.Input)
			if e != nil {
				// No session or hook has run yet.
				return agent.Result{}, errors.Join(e, s.journal.ReleaseGroup(*s.q.Group), s.Close())
			}
			defer stop()
			c.EntryConfirmation = true
			b := c.Boundary
			rect := control.MonitorRect{Left: b.ScreenLeft, Top: b.ScreenTop, Width: b.ScreenWidth, Height: b.ScreenHeight}
			c.Positions = s.o.positionPolicy(s.q.Group.Group, s.q.Group.Revision, rect, skip || s.replace)
			if port, ok := d.Input.(interface {
				UseEntryCheckpoint(*wininput.EntryCheckpoint, *wininput.EntryCheckpoint)
			}); ok {
				if skip {
					port.UseEntryCheckpoint(&checkpoint, nil)
				} else if s.resume != nil {
					port.UseEntryCheckpoint(nil, s.resume)
				}
			}
			s.resume = nil
		}
		var motion localMotionRelease
		if s.strict != nil {
			c.Positions.StrictResult = motion.record
		}
		var finish func()
		if s.route != nil {
			child, cancel := context.WithCancelCause(ctx)
			ctx = child
			done := make(chan struct{})
			go func() { defer close(done); s.watchAllocation(child, cancel) }()
			finish = func() {
				cancel(context.Canceled)
				<-done
			}
		}
		session := run
		if s.creditReceiver != nil {
			session = func(child context.Context, config agent.Config, deps agent.Dependencies) (agent.Result, error) {
				settle, stop := s.creditReceiver.StartMotionReceipts(child)
				defer stop()
				config.Positions.Pause = s.pause
				config.Positions.Settle = settle
				config.Positions.Recover = s.creditReceiver.RecoverMotion
				return run(child, config, deps)
			}
		}
		if s.releaseLane != nil {
			session = s.releaseLane.guard(session)
		}
		result, e := session(ctx, c, d)
		if finish != nil {
			finish()
		}
		// A new lease after any interruption starts from a fresh sequential
		// anchor. Re-enabling ranges requires a new bilateral review.
		s.q.PauseMotion = false
		s.q.ReplaceMotion = false
		report := result.Recovery
		if errors.Is(e, agent.ErrRecoveryUnverified) || result.FinalState != control.StateLocal || !report.Verified() {
			return result, errors.Join(e, agent.ErrRecoveryUnverified, s.Close())
		}
		var release error
		if s.q.Group != nil {
			release = s.journal.ReleaseGroup(*s.q.Group)
		} else {
			release = s.journal.Released(s.term)
		}
		if release == nil && s.strict != nil {
			if sent, ok := s.strict.StrictMotionEnd(); ok && !motion.uncertain {
				state := s.journal.State()
				motion.command = state.Transition.Command
				motion.end.Device = state.Document.Local
				motion.end.Generation = state.Floor
				motion.end.Sent = sent
				s.o.motionRelease.Store(&motion)
			}
		}
		var save error
		if release == nil && s.addressSession != nil && s.addressSession.MotionAddressVerified() {
			save = s.journal.SaveMotionAddress(s.address, s.q.MotionAddress, s.q.MotionPort, *s.q.Group)
		}
		s.q.MotionAddress = ""
		if err := errors.Join(release, s.Close()); err != nil {
			return result, errors.Join(e, agent.ErrRecoveryUnverified, err)
		}
		if save != nil {
			return result, errors.Join(e, save)
		}
		// A replacement decision authorizes a single connection. On recovery
		// both peers deterministically resume the sequential confirmation mode.
		if skip {
			s.q.Intent = "entry-confirm"
			if errors.Is(e, peer.ErrPositionDelay) || errors.Is(e, application.ErrCursorEntryMismatch) {
				s.resume = &checkpoint
				if stats := s.o.positions.Load(); stats != nil {
					stats.fallback.Store(true)
				}
			}
		}
		// Only the live supervisor may continue a verified session. A new
		// process must review a new command instead of replaying this one.
		if s.q.Group != nil && !s.spent {
			next := *s.q.Group
			next.Expected = s.term
			next.ID = v1.SeedID("group-resume", next.ID)
			s.q.Group = &next
		}
		return result, e
	}
}

// Closing a source by itself cannot certify OS key release.
func (s *nativePairSource) Close() error {
	if s.pause != nil {
		s.pause.Stop()
		if stats := s.o.positions.Load(); stats != nil {
			stats.droppedUntil.Store(0)
		}
		s.pause = nil
	}
	s.addressSession = nil
	s.creditReceiver = nil
	if s.releaseLane != nil {
		s.releaseLane.raw.Close()
		s.releaseLane = nil
	}
	if s.journal == nil {
		return nil
	}
	if s.link != nil {
		s.link.Close()
		s.link = nil
	}
	j := s.journal
	s.journal = nil
	return j.Close()
}

func beginConfirmation(input agent.InputBoundaryPort) (func(), error) {
	tracker, ok := input.(interface{ BeginEntryConfirmation() (func(), error) })
	if !ok {
		return nil, transport.ErrUnsupportedFrame
	}
	return tracker.BeginEntryConfirmation()
}
