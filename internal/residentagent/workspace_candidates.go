package residentagent

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

const maxCandidates = 2

type codecPreparation func(v1.Binding, transport.AuthenticatedPeerContext, *transport.PreparedInput) (*transport.PreparedInput, error)

// A warmed channel stops at pinned TLS. Only the session goroutine can
// exchange the handoff decision, mutate the journal or start a receiver.
type warmCandidate struct {
	binding v1.Binding
	expires time.Time
	cancel  context.CancelFunc
	ready   chan struct{}
	link    *pairLink
	detach  func() bool
}

func (h *HandoffRun) discard() {
	for _, p := range h.pending {
		p.cancel()
	}
	clear(h.pending)
	if h.selected != nil {
		h.selected.raw.Close()
		h.selected = nil
	}
}

func (h *HandoffRun) hints(ctx context.Context, l *pairLink, current v1.Binding, routes []string) {
	if !h.PrepareCandidates {
		return
	}
	h.discard()
	h.owner.DiscardCandidates()
	if len(routes) == 0 || len(routes) > maxCandidates {
		return
	}
	state := l.journal.State()
	seen := map[string]bool{current.Target: true, h.Source: true}
	space := h.Plan.Spaces[h.Plan.Active]
	for _, id := range routes {
		dst := h.Plan.Displays[space.Routes[id].To.Display].Device
		if seen[dst] {
			continue
		}
		select {
		case h.slots <- struct{}{}:
		default:
			continue
		}
		now := time.Now()
		b, err := h.owner.Prepare(id, now)
		if err != nil {
			<-h.slots
			continue
		}
		seen[dst] = true
		expiry := now.Add(v1.CandidateTTL)
		bounded, cancel := context.WithDeadline(ctx, expiry)
		p := &warmCandidate{binding: b, expires: expiry, cancel: cancel, ready: make(chan struct{})}
		h.pending[id] = p
		h.workers.Add(1)
		go h.warm(ctx, bounded, p, l.journal, state)
	}
}

func (h *HandoffRun) warm(session, ctx context.Context, p *warmCandidate, j *appsettings.PairJournal, state appsettings.PairState) {
	defer h.workers.Done()
	defer func() { <-h.slots }()
	raw, review, err := h.Dial(ctx, p.binding.Target)
	if raw == nil {
		return
	}
	detach := context.AfterFunc(ctx, func() { raw.Close() })
	if err != nil || !review.Send.Input || review.Peer != h.Plan.Devices[p.binding.Target].Key || ctx.Err() != nil {
		p.cancel()
		return
	}
	r := PairRun{Sending: true, Stage: state.Stage, Operation: state.Operation, Review: review, Handoff: h}
	if state.Selection != nil {
		active, e := state.Selection.Current()
		if e != nil {
			p.cancel()
			return
		}
		r.Scope, e = active.HandoffDigest()
		if e != nil {
			p.cancel()
			return
		}
	}
	link, err := h.ops.openPair(session, raw, r, j, state, ctx)
	if err != nil || ctx.Err() != nil {
		p.cancel()
		return
	}
	if h.prepareCodec != nil {
		link.prepared, err = h.prepareCodec(p.binding, link.Peer, nil)
		if err != nil {
			p.cancel()
			return
		}
	}
	p.link, p.detach = link, detach
	close(p.ready)
	if h.Prepared != nil {
		select {
		case h.Prepared <- p.binding.Route:
		default:
		}
	}
}

// Never wait for a slow candidate on the input path. Taking a ready
// channel transfers closure responsibility away from its expiry timer.
func (h *HandoffRun) selectCandidate(previous v1.Binding) error {
	now := time.Now()
	var selected v1.Binding
	if p := h.pending[h.next.Route]; p != nil && now.Before(p.expires) {
		select {
		case <-p.ready:
			if p.detach() {
				selected = p.binding
				h.selected = p.link
			}
		default:
		}
	}
	for _, p := range h.pending {
		p.cancel()
	}
	clear(h.pending)
	return h.owner.SelectHandoff(previous, selected, now)
}

func (l *pairLink) prepareCodec(b v1.Binding) (*transport.PreparedInput, error) {
	if l.hop == nil || l.hop.prepareCodec == nil {
		return nil, nil
	}
	cached := l.prepared
	l.prepared = nil
	return l.hop.prepareCodec(b, l.Peer, cached)
}
