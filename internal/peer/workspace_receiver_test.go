package peer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

type workspacePort struct {
	keys     chan uint32
	released chan uint32
	fail     chan bool
}

func (p *workspacePort) Press(_ context.Context, t control.PressedToken) error {
	p.keys <- t.Code
	return nil
}
func (p *workspacePort) Release(_ context.Context, t control.PressedToken) error {
	select {
	case <-p.fail:
		return errors.New("release failed")
	default:
	}
	p.released <- t.Code
	return nil
}
func (p *workspacePort) Move(context.Context, int32, int32) error  { return nil }
func (p *workspacePort) Wheel(context.Context, int32, int32) error { return nil }

func receiverDocument() v1.Document {
	a, b := v1.SeedID("device", "a"), v1.SeedID("device", "b")
	span := control.EdgeSpan{Start: 2, End: 98}
	s := v1.Space{Members: map[string]string{a: "", b: ""}, Routes: map[string]v1.Route{a: {
		From: v1.Port{Display: a, Edge: control.ScreenEdgeRight, Span: span}, To: v1.Port{Display: b, Edge: control.ScreenEdgeLeft, Span: span}, Rearm: 64,
	}}, Grants: []v1.Grant{{Source: a, Target: b, Revision: 1, Input: true}}}
	d := v1.Document{Schema: v1.Schema, Revision: 1, Local: a, Active: a, Devices: map[string]v1.Device{a: {Generation: 1, Key: strings.Repeat("a", 64)}, b: {Generation: 1, Key: strings.Repeat("b", 64)}}, Displays: map[string]v1.Display{a: {Device: a, Confirmed: true}, b: {Device: b, Confirmed: true}}, Spaces: map[string]v1.Space{a: s}}
	return d
}

func TestWorkspaceV1Receiver(t *testing.T) {
	d := receiverDocument()
	a, b := d.Local, d.Other()
	c, err := v1.NewCoordinator(d, 1)
	if err != nil {
		t.Fatal(err)
	}
	d.Local = b
	port := &workspacePort{make(chan uint32, 8), make(chan uint32, 8), make(chan bool, 1)}
	rx, err := NewWorkspaceReceiver(port, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Stop()
	peer := transport.AuthenticatedPeerContext{Role: transport.AuthenticatedPeerConnector, CertificateSHA256: d.Devices[a].Key}
	start := func() (v1.Binding, transport.Frame, transport.Frame) {
		t.Helper()
		now := time.Now()
		lease, err := c.Prepare(a, now)
		if err != nil || c.Commit(lease, now, true, true) != nil {
			t.Fatal(err)
		}
		wire, err := (transport.WorkspaceControl{Kind: "commit", Version: 4, Binding: lease}).Frame()
		if err != nil {
			t.Fatal(err)
		}
		bad := peer
		bad.CertificateSHA256 = d.Devices[b].Key
		if rx.Start(d, bad, lease, wire) == nil {
			t.Fatal("foreign key")
		}
		if err := rx.Start(d, peer, lease, wire); err != nil {
			t.Fatal(err)
		}
		codec, _ := transport.NewInputContext(lease)
		frame, err := codec.Encode(1, control.InputAction{Kind: control.InputKeyDown, Code: 30})
		if err != nil || rx.Deliver(t.Context(), lease, frame) != nil {
			t.Fatal("key down")
		}
		if len(port.keys) != 1 || <-port.keys != 30 {
			t.Fatal("press")
		}
		return lease, wire, frame
	}
	lease, wire, frame := start()
	port.fail <- true
	if err := rx.Deliver(t.Context(), lease, frame); !errors.Is(err, control.ErrDuplicateInput) {
		t.Fatal(err)
	}
	newer := lease
	newer.Term++
	msg, _ := (transport.WorkspaceControl{Version: 4, Kind: "commit", Binding: newer}).Frame()
	if rx.Start(d, peer, newer, msg) == nil {
		t.Fatal("failed release cleared")
	}
	if rx.Stop() != nil || len(port.released) != 1 || <-port.released != 30 {
		t.Fatal("release retry failed")
	}
	if rx.Start(d, peer, lease, wire) == nil {
		t.Fatal("replayed term")
	}
	c.Release(true)
	lease, _, frame = start()
	if err := rx.Renew(lease); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-port.released:
		if code != 30 {
			t.Fatal(code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("idle lease kept key down")
	}
	if ok, e := rx.StopAtBoundary(lease, 1, false); ok || e != nil {
		t.Fatal("expired boundary", e)
	}
	if rx.Deliver(t.Context(), lease, frame) == nil || rx.Renew(lease) == nil {
		t.Fatal("expired lease revived")
	}
}

func TestPreparedInputAdmission(t *testing.T) {
	d := receiverDocument()
	a, b := d.Local, d.Other()
	c, err := v1.NewCoordinator(d, 1)
	if err != nil {
		t.Fatal(err)
	}
	d.Local = b
	p := transport.AuthenticatedPeerContext{Role: transport.AuthenticatedPeerConnector, CertificateSHA256: d.Devices[a].Key}
	port := &workspacePort{make(chan uint32, 4), make(chan uint32, 4), make(chan bool, 1)}
	rx, err := NewWorkspaceReceiver(port, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Stop()
	var prior transport.Frame
	for i := 0; i < 3; i++ {
		lease, e := c.Prepare(a, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		pre, e := transport.PrepareInput(lease, p)
		if e != nil {
			t.Fatal(e)
		}
		codec, e := transport.NewInputContext(lease)
		if e != nil {
			t.Fatal(e)
		}
		frame, e := codec.Encode(1, control.InputAction{Kind: control.InputKeyDown, Code: 30})
		if e != nil {
			t.Fatal(e)
		}
		if rx.Deliver(t.Context(), lease, frame) == nil {
			t.Fatal("input before commit")
		}
		msg := transport.WorkspaceControl{Kind: "prepare", Version: 4, Binding: lease}
		wire, e := msg.Frame()
		if e != nil || rx.StartPrepared(d, p, lease, wire, pre) == nil {
			t.Fatal("prepare admitted")
		}
		msg.Kind = "commit"
		wire, e = msg.Frame()
		if e != nil || c.Commit(lease, time.Now(), true, true) != nil {
			t.Fatal("commit failed")
		}
		other := lease
		other.Epoch = v1.SeedID("epoch", "old")
		stale, e := transport.PrepareInput(other, p)
		if e != nil || rx.StartPrepared(d, p, lease, wire, stale) == nil {
			t.Fatal("stale candidate")
		}
		foreign := p
		foreign.Role = transport.AuthenticatedPeerListener
		if rx.StartPrepared(d, foreign, lease, wire, pre) == nil {
			t.Fatal("role change")
		}
		revoked := d.Clone()
		revoked.Spaces[d.Active].Grants[0].Input = false
		if rx.StartPrepared(revoked, p, lease, wire, pre) == nil {
			t.Fatal("revoked grant")
		}
		if e = rx.StartPrepared(d, p, lease, wire, pre); e != nil {
			t.Fatal(e)
		}
		if len(port.keys) != 0 {
			t.Fatal("early frame replayed")
		}
		if i == 1 {
			if rx.Deliver(t.Context(), lease, prior) == nil || len(port.keys) != 0 || rx.Deliver(t.Context(), lease, frame) == nil {
				t.Fatal("stale frame did not retire stream")
			}
		} else {
			if e = rx.Deliver(t.Context(), lease, frame); e != nil || len(port.keys) != 1 || <-port.keys != 30 {
				t.Fatal("first press", e)
			}
			prior = frame
		}
		if rx.Stop() != nil || rx.StartPrepared(d, p, lease, wire, pre) == nil {
			t.Fatal("retired lease reused")
		}
		c.Release(true)
	}
	if len(port.released) != 2 {
		t.Fatal("release count", len(port.released))
	}
}
