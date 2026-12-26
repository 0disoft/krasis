package residentagent

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

const edgeWindow = 64

// Delivered+1 through OmittedEnd are unsent, button-free moves replaced
// by a locally observed crossing. No sequence from this interval is reused.
type edgeReceipt struct {
	Previous              v1.Binding
	Delivered, OmittedEnd uint64
	Route                 string
	Height                control.EdgeHeight
}
type edgeMessage struct {
	Phase   string
	Binding v1.Binding
	Edge    edgeReceipt
}

func (m edgeMessage) frame() transport.Frame {
	raw, _ := json.Marshal(m)
	return transport.Frame{Kind: transport.MessageControl, Payload: raw}
}
func readEdge(f transport.Frame, phase string) (edgeMessage, bool) {
	var m edgeMessage
	if f.Kind != transport.MessageControl || len(f.Payload) > 2048 || json.Unmarshal(f.Payload, &m) != nil || m.Phase != phase || !m.Binding.Valid() || !bytes.Equal(m.frame().Payload, f.Payload) {
		return edgeMessage{}, false
	}
	return m, true
}
func (e edgeReceipt) valid(d v1.Document, source string) bool {
	b := e.Previous
	routes := d.Spaces[d.Active].Routes
	prev, ok := routes[b.Route]
	next, found := routes[e.Route]
	if !ok || !found || !b.Valid() || b.Workspace != d.Active || b.Revision != d.Revision || b.Source != source || !d.AllowsInput(source, b.Target, b.Grant) || d.Displays[prev.To.Display].Device != b.Target || prev.To.Display != next.From.Display || e.Height == 0 || !e.Height.Valid() || e.OmittedEnd < e.Delivered || e.OmittedEnd-e.Delivered > edgeWindow {
		return false
	}
	id, _, allowed := d.Resolve(next.From.Display, next.From.Edge, e.Height)
	dst := d.Displays[next.To.Display].Device
	return d.Live(dst) && allowed && id == e.Route && (dst == source || d.Permissions(source, dst).Input)
}
func (h *HandoffRun) validEntry(b v1.Binding, e edgeReceipt) bool {
	route := h.Plan.Spaces[h.Plan.Active].Routes[b.Route]
	if e == (edgeReceipt{}) {
		return h.Plan.Displays[route.From.Display].Device == h.Source
	}
	return e.valid(h.Plan, h.Source) && e.Route == b.Route && e.Height == h.Height && b.Term > e.Previous.Term && b.Session != e.Previous.Session && b.Epoch != e.Previous.Epoch && b.Lease != e.Previous.Lease
}

// Look ahead only at an already queued prefix. If the first non-move is
// not a trusted boundary, replay the lookahead in order on the same lease.
func (h *HandoffRun) collapse(first HandoffEvent) HandoffEvent {
	if !h.ConfirmEdges || len(h.held) != 0 || len(h.backlog) != 0 || !plainMove(first) {
		return first
	}
	for len(h.backlog) < edgeWindow {
		select {
		case ev, ok := <-h.Events:
			if !ok {
				return first
			}
			if ev.Route != "" && ev.Candidates == nil && ev.Action == (control.InputAction{}) && !ev.ObservedAt.IsZero() {
				h.omitted = uint64(len(h.backlog) + 1)
				h.backlog = nil
				return ev
			}
			h.backlog = append(h.backlog, ev)
			if !plainMove(ev) {
				return first
			}
		default:
			return first
		}
	}
	return first
}
func plainMove(e HandoffEvent) bool {
	return e.Candidates == nil && e.Route == "" && e.Action.Kind == control.InputPointerMove && e.Action.Validate() == nil
}

func (l *pairLink) closeEdge(b v1.Binding, seq uint64) error {
	h := l.hop
	e := edgeReceipt{b, seq, seq + h.omitted, h.next.Route, h.next.Height}
	h.omitted = 0
	request := edgeMessage{"edge-end", b, e}
	if err := l.Writer.WriteFrame(request.frame()); err != nil {
		return err
	}
	f, err := l.Reader.ReadFrame()
	if err != nil {
		return err
	}
	if m, ok := readEdge(f, "edge-released"); ok && m.Binding == b && m.Edge == e && e.valid(h.Plan, h.Source) {
		if err = l.releaseGroup(b.Term); err != nil {
			return err
		}
		h.previous = e
		return h.selectCandidate(b)
	}
	// The old owner can confirm cleanup but decline an uncertain coordinate.
	if m, err := transport.DecodeWorkspaceControl(f); err == nil && m.Binding == b && m.Kind == "released" {
		if err = l.releaseGroup(b.Term); err != nil {
			return err
		}
	}
	return v1.ErrDenied
}

func (l *pairLink) verifyExit(ctx context.Context, e edgeReceipt) bool {
	h := l.hop
	if !e.valid(l.doc, h.Source) {
		return false
	}
	bounded, cancel := context.WithTimeout(ctx, v1.LeaseTTL)
	defer cancel()
	port := l.doc.Spaces[l.doc.Active].Routes[e.Route].From
	actual, err := h.ReadBoundary(bounded, port)
	return err == nil && bounded.Err() == nil && actual == e.Height && l.check() == nil
}
