package residentagent

import (
	"context"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
)

// A destination picker belongs to one entered lease only. Never carry a
// click queued on B across a simultaneous boundary crossing to C.
type destinationPicker struct {
	routes   map[string]HandoffEvent
	requests chan destinationRequest
	closed   chan struct{}
}
type destinationRequest struct {
	event   HandoffEvent
	ctx     context.Context
	entered chan struct{}
}

func (h *HandoffRun) destinations(target, alias string) *destinationPicker {
	d := h.Plan
	space := d.Spaces[d.Active]
	picker := &destinationPicker{routes: map[string]HandoffEvent{}, requests: make(chan destinationRequest), closed: make(chan struct{})}
	seen := map[string]bool{}
	for id, r := range space.Routes {
		dst := d.Displays[r.To.Display]
		if r.From.Display != space.Routes[h.Route].To.Display || !dst.Confirmed || dst.Device == h.Source || dst.Device == target || !d.Permissions(h.Source, dst.Device).Input {
			continue
		}
		pin := d.Devices[dst.Device].Key
		if seen[pin] {
			delete(picker.routes, pin)
			continue
		}
		seen[pin] = true
		span := r.From.Span
		picker.routes[pin] = HandoffEvent{Route: id, Height: control.NormalizeEdgeHeight(span.Start+span.End, 0, 201)}
	}
	o := h.ops
	o.mu.Lock()
	o.workspacePicker = picker
	o.peerAlias, o.sessionFingerprint = alias, d.Devices[target].Key
	o.mu.Unlock()
	if h.arrival != nil {
		close(h.arrival)
		h.arrival = nil
	}
	return picker
}

func (o *Operations) closePicker(p *destinationPicker) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.workspacePicker == p {
		o.workspacePicker = nil
		o.peerAlias, o.sessionFingerprint = "", ""
		close(p.closed)
	}
}

func (o *Operations) pickDestination(ctx context.Context, p *destinationPicker, done <-chan struct{}, req localapi.OperationRequest) (localapi.OperationResult, error) {
	ev, ok := p.routes[req.Fingerprint]
	if !ok {
		return rejected("connection_not_configured"), nil
	}
	peer, ok := o.updatePeer(req.Fingerprint)
	if !ok || peer.Alias != req.PeerAlias {
		return rejected("peer_not_found"), nil
	}
	choice := destinationRequest{event: ev, ctx: ctx, entered: make(chan struct{})}
	select {
	case <-ctx.Done():
		return rejected("operation_cancelled"), nil
	case <-p.closed:
		return rejected("input_switch_busy"), nil
	case p.requests <- choice:
	}
	select {
	case <-choice.entered:
		return completed("connect_started"), nil
	case <-ctx.Done():
		return rejected("operation_cancelled"), nil
	case <-done:
		return rejected("connection_not_configured"), nil
	}
}
