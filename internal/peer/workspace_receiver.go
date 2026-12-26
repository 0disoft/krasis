package peer

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// WorkspaceReceiver serializes delivery and cleanup on a single destination.
// The supervisor owns one receiver per input port across all channels. It
// supplies the durable term floor, and must Stop on revocation or disconnect.
type WorkspaceReceiver struct {
	mu      sync.Mutex
	port    application.InputPort
	pressed control.PressedState
	floor   uint64
	active  v1.Binding
	stream  control.InputStream
	codec   transport.InputContext
	expiry  time.Time
	timer   *time.Timer
}

func NewWorkspaceReceiver(port application.InputPort, floor uint64) (*WorkspaceReceiver, error) {
	if port == nil || floor == 0 {
		return nil, v1.ErrInvalid
	}
	return &WorkspaceReceiver{port: port, floor: floor}, nil
}

// Start requires an independently approved binding, verified peer and matching
// wire commit. A peer never selects its own grant, destination or term.
func (r *WorkspaceReceiver) Start(d v1.Document, peer transport.AuthenticatedPeerContext, approved v1.Binding, commit transport.Frame) error {
	return r.StartPrepared(d, peer, approved, commit, nil)
}

// StartPrepared applies the same admission checks to speculative codecs.
// The stream and its sequence state are always fresh.
func (r *WorkspaceReceiver) StartPrepared(d v1.Document, peer transport.AuthenticatedPeerContext, approved v1.Binding, commit transport.Frame, prepared *transport.PreparedInput) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, err := transport.DecodeWorkspaceControl(commit)
	if err != nil || m.Kind != "commit" || m.Binding != approved || peer.Validate() != nil || r.active.Valid() || r.pressed.Count() != 0 || approved.Term <= r.floor || d.Validate() != nil || approved.Target != d.Local || approved.Workspace != d.Active || approved.Revision != d.Revision || peer.CertificateSHA256 != d.Devices[approved.Source].Key {
		return v1.ErrDenied
	}
	s := d.Spaces[d.Active]
	path, ok := s.Routes[approved.Route]
	if !ok || !d.Displays[path.From.Display].Confirmed || !d.Displays[path.To.Display].Confirmed || d.Displays[path.To.Display].Device != d.Local {
		return v1.ErrDenied
	}
	for _, g := range s.Grants {
		if g.Source != approved.Source || g.Target != approved.Target || !g.Input || g.Revision != approved.Grant {
			continue
		}
		stream, err := control.NewInputStream(approved.Session, approved.Epoch)
		if err != nil {
			return err
		}
		codec, err := prepared.AfterCommit(approved, peer)
		if err != nil {
			return err
		}
		r.floor, r.active, r.stream, r.codec = approved.Term, approved, stream, codec
		r.arm()
		return nil
	}
	return v1.ErrDenied
}

func (r *WorkspaceReceiver) arm() {
	if r.timer != nil {
		r.timer.Stop()
	}
	r.expiry = time.Now().Add(v1.LeaseTTL)
	key := r.active
	r.timer = time.AfterFunc(v1.LeaseTTL, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.active == key && !time.Now().Before(r.expiry) {
			r.stop()
		}
	})
}

// Renew is only called after the supervisor confirms continued authority.
func (r *WorkspaceReceiver) Renew(b v1.Binding) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != b || !b.Valid() {
		return v1.ErrDenied
	}
	if !time.Now().Before(r.expiry) {
		return errors.Join(v1.ErrDenied, r.stop())
	}
	r.arm()
	return nil
}

func (r *WorkspaceReceiver) Deliver(ctx context.Context, b v1.Binding, f transport.Frame) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b != r.active || r.active.Term == 0 {
		return v1.ErrDenied
	}
	if ctx.Err() != nil || !time.Now().Before(r.expiry) {
		return errors.Join(v1.ErrDenied, r.stop())
	}
	seq, a, err := r.codec.Decode(f)
	if err != nil {
		return errors.Join(err, r.stop())
	}
	next, err := r.stream.Accept(control.InputEnvelope{SessionID: b.Session, Epoch: b.Epoch, Sequence: seq})
	if err != nil {
		return errors.Join(err, r.stop())
	}
	r.stream = next
	return r.apply(ctx, a)
}
func (r *WorkspaceReceiver) apply(ctx context.Context, a control.InputAction) error {
	var err error
	bounded, cancel := context.WithDeadline(ctx, r.expiry)
	defer cancel()
	if token, down, ok := a.PressedToken(); ok {
		if down {
			err = application.InjectPress(bounded, &r.pressed, r.port, token)
		} else {
			_, err = application.InjectRelease(bounded, &r.pressed, r.port, token)
		}
	} else if a.Kind == control.InputPointerMove {
		err = r.port.Move(bounded, a.DeltaX, a.DeltaY)
	} else if a.Kind == control.InputWheel {
		err = r.port.Wheel(bounded, a.DeltaX, a.DeltaY)
	} else {
		err = v1.ErrInvalid
	}
	if err != nil || bounded.Err() != nil {
		return errors.Join(err, bounded.Err(), r.stop())
	}
	return nil
}

// Stop can be retried after an uncertain release. A remaining pressed token
// prevents all activation, even for a higher term.
// StopAtBoundary checks the final sequence and retires the lease under
// the same lock as expiry. A rejected crossing still releases held input.
func (r *WorkspaceReceiver) StopAtBoundary(b v1.Binding, delivered uint64, omitted bool) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active.Valid() && r.active != b {
		return false, v1.ErrDenied
	}
	ok := b.Valid() && r.active == b && time.Now().Before(r.expiry) && delivered != ^uint64(0) && r.stream.NextSequence == delivered+1 && (!omitted || r.pressed.Count() == 0)
	return ok, r.stop()
}

func (r *WorkspaceReceiver) Stop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stop()
}
func (r *WorkspaceReceiver) stop() error {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.active = v1.Binding{}
	r.stream = control.InputStream{}
	r.codec = transport.InputContext{}
	ctx, cancel := context.WithTimeout(context.Background(), application.InputFailureCleanupTimeout)
	defer cancel()
	report, err := application.ReleaseAll(ctx, &r.pressed, r.port)
	if report.Remaining != 0 {
		return errors.Join(v1.ErrDenied, err)
	}
	return err
}

// DeliverV3 checks sequence and target while holding the same lock as expiry
// and cleanup. A button is never injected after a mismatched readback.
func (r *WorkspaceReceiver) DeliverV3(ctx context.Context, b v1.Binding, f transport.Frame, stream *transport.CursorStream, rect control.MonitorRect) (transport.Frame, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b != r.active || !b.Valid() {
		return transport.Frame{}, v1.ErrDenied
	}
	p, err := stream.Decode(f)
	if err != nil || p.Binding != b.Reference() || ctx.Err() != nil || !time.Now().Before(r.expiry) {
		return transport.Frame{}, errors.Join(v1.ErrDenied, r.stop())
	}
	verified := false
	if p.Target != nil {
		pos, ok := r.port.(application.CursorPositionPort)
		if !ok || !rect.Valid() {
			return p.Receipt(false, false), errors.Join(v1.ErrDenied, r.stop())
		}
		x, y := p.Target.Pixels(rect)
		bounded, cancel := context.WithDeadline(ctx, r.expiry)
		defer cancel()
		move := p.Action.Kind == control.InputPointerMove
		if move {
			err = pos.SetCursorPosition(bounded, x, y)
		}
		if err == nil {
			ax, ay, e := pos.CursorPosition(bounded)
			verified = e == nil && ax == x && ay == y && bounded.Err() == nil
		}
		if !verified {
			return p.Receipt(move && err == nil, false), errors.Join(v1.ErrDenied, err, r.stop())
		}
		if move {
			return p.Receipt(true, true), nil
		}
	}
	if !time.Now().Before(r.expiry) || ctx.Err() != nil {
		return p.Receipt(false, verified), errors.Join(v1.ErrDenied, r.stop())
	}
	err = r.apply(ctx, p.Action)
	return p.Receipt(err == nil, verified), err
}
