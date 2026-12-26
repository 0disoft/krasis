package residentagent

import (
	"context"
	"encoding/binary"
	"net"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// HandoffEvent is ordered by the physical source. A route event comes from
// the trusted display supervisor, never from a forwarded input packet.
type HandoffEvent struct {
	// Timestamp from the local boundary observer. Manual switches omit it.
	ObservedAt time.Time `json:"-"`
	// A non-nil list replaces the current hints. An empty list cancels them.
	Candidates []string
	Action     control.InputAction
	Route      string
	Height     control.EdgeHeight
}

// BoundaryHandoff keeps the detector's timestamp across queueing. The
// sender still verifies continuity and the physical source's direct grant.
func BoundaryHandoff(view v1.Document, display string, intent control.BoundaryIntent) (HandoffEvent, error) {
	id, _, ok := view.Resolve(display, intent.Edge, intent.Height)
	if !ok || intent.DecidedAt.IsZero() {
		return HandoffEvent{}, v1.ErrDenied
	}
	return HandoffEvent{Route: id, Height: intent.Height, ObservedAt: intent.DecidedAt}, nil
}

// HandoffRun is a locally reviewed overlay. Each destination independently
// selects its incoming route. Dial returns a direct channel to the next peer.
type HandoffRun struct {
	ConfirmEdges bool
	ReadBoundary func(context.Context, v1.Port) (control.EdgeHeight, error)
	previous     edgeReceipt
	backlog      []HandoffEvent
	omitted      uint64

	// Opt-in only. Dial must support concurrent cancellable calls. Prepared
	// reports TLS readiness without granting input or waiting for a reader.
	PrepareCandidates       bool
	Timing                  chan<- HandoffMark
	Prepared                chan<- string
	Plan                    v1.Document
	Approved, Source, Route string
	Height                  control.EdgeHeight
	Check                   func() error
	Events                  <-chan HandoffEvent
	Dial                    func(context.Context, string) (net.Conn, v1.PairReview, error)
	Enter                   func(context.Context, v1.Port, control.EdgeHeight) error

	// Only the comparative test harness supplies speculative codec preparation.
	prepareCodec  codecPreparation
	arrival       chan struct{}
	ops           *Operations
	pending       map[string]*warmCandidate
	selected      *pairLink
	slots         chan struct{}
	lookup        chan struct{}
	workers       *sync.WaitGroup
	owner         *v1.Coordinator
	next          HandoffEvent
	held, blocked map[control.PressedToken]bool
}

func (h HandoffRun) snapshot(sender bool) (*HandoffRun, error) {
	digest, err := h.Plan.HandoffDigest()
	if err != nil || digest != h.Approved || h.Check == nil || sender != (h.Source == h.Plan.Local) ||
		sender && (h.Events == nil || h.Dial == nil) || !sender && h.Enter == nil {
		return nil, v1.ErrDenied
	}
	if h.ConfirmEdges && (sender && h.Enter == nil || !sender && h.ReadBoundary == nil) {
		return nil, v1.ErrDenied
	}
	h.previous, h.omitted, h.backlog = edgeReceipt{}, 0, nil
	h.Plan = h.Plan.Clone()
	h.held = make(map[control.PressedToken]bool)
	h.blocked = make(map[control.PressedToken]bool)
	h.owner = nil
	h.selected = nil
	if sender && h.PrepareCandidates {
		h.pending = make(map[string]*warmCandidate)
		h.workers = new(sync.WaitGroup)
		h.lookup = make(chan struct{}, 1)
		h.slots = make(chan struct{}, maxCandidates)
	}
	h.next = HandoffEvent{}
	return &h, h.Check()
}

func (h *HandoffRun) suppress(a control.InputAction) bool {
	k, down, ok := a.PressedToken()
	if !ok {
		return false
	}
	if h.blocked[k] {
		if !down {
			delete(h.blocked, k)
		}
		return true
	}
	if down {
		h.held[k] = true
	} else {
		delete(h.held, k)
	}
	return false
}

func (h *HandoffRun) link(listener bool, pair v1.Document, r PairRun, l *pairLink, validate func() error) (*pairLink, error) {
	d := h.Plan
	route, ok := d.Spaces[d.Active].Routes[h.Route]
	src, dst := pair.Local, pair.Other()
	if !r.Sending {
		src, dst = dst, src
	}
	if !ok || src != h.Source || pair.Local != d.Local || d.Displays[route.To.Display].Device != dst ||
		!d.Displays[route.From.Display].Confirmed || !d.Displays[route.To.Display].Confirmed ||
		!d.Permissions(src, dst).Input || !pair.Permissions(src, dst).Input ||
		d.Devices[src].Key != pair.Devices[src].Key || d.Devices[dst].Key != pair.Devices[dst].Key ||
		d.Displays[r.Review.LocalDisplay].Device != pair.Local || d.Displays[r.Review.RemoteDisplay].Device != pair.Other() ||
		(r.Sending && route.To.Display != r.Review.RemoteDisplay) || (!r.Sending && route.To.Display != r.Review.LocalDisplay) {
		return nil, v1.ErrDenied
	}
	j := l.journal
	state := j.State()
	branch := state.Selection == nil && state.Stage != 0 && state.Document.Active != pair.Active
	if state.Pending != nil || state.Retired || state.Outstanding && (state.Selection != nil || state.Split.Digest != h.Approved) ||
		branch && (!r.Sending || !state.Committed || state.Document.Local != src || state.Stage != r.Stage ||
			state.Operation != r.Operation || state.CurrentPlan() != r.Review.Plan || state.ReviewedPlan != "") {
		return nil, v1.ErrDenied
	}
	prior := l.check
	l.check = func() error {
		if err := prior(); err != nil {
			return err
		}
		return h.Check()
	}
	if err := l.check(); err != nil {
		return nil, err
	}
	pd, err := pair.PairDigest()
	if err != nil {
		return nil, err
	}
	m := transport.PairDecision{Version: 1, Phase: "handoff", Source: src, Operation: v1.SeedID("handoff", r.Operation+h.Route+pd), Digest: h.Approved, Floor: max(1, state.Floor)}
	if state.Selection != nil {
		m.Operation = v1.SeedID("selected-handoff", m.Operation+r.Scope)
	}
	if h.ConfirmEdges {
		m.Operation = v1.SeedID("confirmed-edges", m.Operation)
	}
	floor, err := l.ExchangePair(m, listener)
	if err != nil {
		return nil, err
	}
	if r.Sending {
		buf := binary.BigEndian.AppendUint32(nil, uint32(h.Height))
		if err = l.Writer.WriteFrame(transport.Frame{Kind: transport.MessageControl, Payload: buf}); err != nil {
			return nil, err
		}
	} else {
		f, e := l.Reader.ReadFrame()
		if e != nil {
			return nil, e
		}
		if f.Kind != transport.MessageControl || len(f.Payload) != 4 {
			return nil, v1.ErrDenied
		}
		h.Height = control.EdgeHeight(binary.BigEndian.Uint32(f.Payload))
	}
	id, mapped, ok := d.Resolve(route.From.Display, route.From.Edge, h.Height)
	if !ok || id != h.Route || !route.From.Span.Contains(h.Height) {
		return nil, v1.ErrDenied
	}
	if err = validate(); err != nil {
		return nil, err
	}
	if err = l.check(); err != nil {
		return nil, err
	}
	if !branch && state.Selection == nil {
		if err = j.Prepare(r.Operation, r.Review.Plan, r.Stage, pair); err != nil {
			return nil, err
		}
	}
	// A fresh review alone cannot clear an uncertain release. The peer
	// must first pass its durable outstanding-input check.
	m.Phase, m.Floor = "handoff-prepared", floor
	if _, err = l.ExchangePair(m, listener); err != nil {
		return nil, err
	}
	if err = l.check(); err != nil {
		return nil, err
	}
	if err = commitRoute(j, d.Revision, h.Approved, pair.Other(), floor); err != nil {
		return nil, err
	}
	m.Phase, m.Floor = "handoff-committed", floor
	if _, err = l.ExchangePair(m, listener); err != nil {
		return nil, err
	}
	l.doc, l.hop = d, h
	if !r.Sending {
		l.enter = func(ctx context.Context) error { return h.Enter(ctx, route.To, mapped) }
	}
	return l, l.check()
}

func (o *Operations) driveHandoff(ctx context.Context, r PairRun, l *pairLink) (result error) {
	h := r.Handoff
	h.ops = o
	h.arrival = nil
	if h.PrepareCandidates {
		defer h.workers.Wait()
		defer h.discard()
	}
	space := h.Plan.Spaces[h.Plan.Active]
	defer func() {
		if h.owner != nil {
			h.owner.Release(result == nil)
		}
	}()
	for {
		err := func() error {
			raw := l.raw
			defer raw.Close()
			stop := context.AfterFunc(ctx, func() { raw.Close() })
			defer stop()
			return l.send(ctx, nil)
		}()
		if err != nil {
			return err
		}
		// send returns success only after a matching released frame and a
		// durable local release. No candidate can receive input before this point.
		if h.next.Route == "" {
			return nil
		}
		route, ok := space.Routes[h.next.Route]
		if !ok || route.From.Display != space.Routes[h.Route].To.Display ||
			!route.From.Span.Contains(h.next.Height) || !h.Plan.Displays[route.To.Display].Confirmed {
			return v1.ErrDenied
		}
		dst := h.Plan.Displays[route.To.Display].Device
		if dst == h.Source {
			if h.ConfirmEdges {
				id, height, ok := h.Plan.Resolve(route.From.Display, route.From.Edge, h.next.Height)
				if !ok || id != h.next.Route || h.Check() != nil {
					return v1.ErrDenied
				}
				bounded, cancel := context.WithTimeout(ctx, v1.LeaseTTL)
				defer cancel()
				return h.Enter(bounded, route.To, height)
			}
			return nil
		}
		if !h.Plan.Permissions(h.Source, dst).Input {
			return v1.ErrDenied
		}
		if err = h.Check(); err != nil {
			return err
		}
		for k := range h.held {
			h.blocked[k] = true
		}
		clear(h.held)
		h.Route, h.Height = h.next.Route, h.next.Height
		h.next = HandoffEvent{}
		if h.selected != nil {
			next := h.selected
			next.drain = r.drain
			h.selected = nil
			stop := context.AfterFunc(ctx, func() { next.raw.Close() })
			l, err = next.activate()
			stop()
			next.activate = nil
			if err != nil {
				next.raw.Close()
				return err
			}
			continue
		}
		bounded, cancel := context.WithTimeout(ctx, v1.LeaseTTL)
		raw, review, err := h.Dial(bounded, dst)
		cancel()
		if err != nil {
			if raw != nil {
				raw.Close()
			}
			return err
		}
		if raw == nil {
			return v1.ErrDenied
		}
		if !review.Send.Input || review.Peer != h.Plan.Devices[dst].Key {
			raw.Close()
			return v1.ErrDenied
		}
		r.Review = review
		stop := context.AfterFunc(ctx, func() { raw.Close() })
		l, err = o.preparePair(ctx, raw, r, l.journal)
		stop()
		if err != nil {
			raw.Close()
			return err
		}
	}
}
