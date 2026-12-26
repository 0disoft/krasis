package application

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

const MaxPointerMoveBatch = 64

// HandlePointerMoveBatch consumes every original, ordered envelope before one
// bounded pointer injection. Callers may combine only already decoded adjacent
// pointer moves, never cross a discrete/control frame, or omit an envelope.
// Success renews liveness only after injection, just like a single input.
func (runtime *SessionRuntime) HandlePointerMoveBatch(ctx context.Context, envelopes []control.InputEnvelope, move control.InputAction, now func() time.Time, timeout time.Duration) error {
	_, err := runtime.HandlePointerMoveBatchResult(ctx, envelopes, move, now, timeout)
	return err
}

func (runtime *SessionRuntime) HandlePointerMoveBatchResult(ctx context.Context, envelopes []control.InputEnvelope, move control.InputAction, now func() time.Time, timeout time.Duration) (InputDisposition, error) {
	if len(envelopes) == 0 || len(envelopes) > MaxPointerMoveBatch || move.Kind != control.InputPointerMove || move.Validate() != nil || now == nil || timeout <= 0 {
		return InputDispositionRejected, errors.New("invalid pointer move batch")
	}
	var outcome InputDisposition
	err := runtime.handleInputActions(ctx, envelopes, move, now, timeout, nil, &outcome, false)
	return outcome, err
}

type PositionInput interface {
	MovePath(context.Context, control.PointerPath) error
}

// The path can only grow via contiguous, validated pointer frames. Consume
// every envelope under the lease lock and issue exactly one OS placement.
func (r *SessionRuntime) HandlePositionPath(ctx context.Context, p control.PointerPath, now func() time.Time, timeout time.Duration) error {
	_, err := r.HandlePositionPathResult(ctx, p, now, timeout)
	return err
}

// A retired stream may consume envelopes without moving the pointer.
// Only the disposition established under the runtime lock can attest application.
func (r *SessionRuntime) HandlePositionPathResult(ctx context.Context, p control.PointerPath, now func() time.Time, timeout time.Duration) (InputDisposition, error) {
	if p.Count() == 0 || now == nil || timeout <= 0 {
		return InputDispositionRejected, control.ErrInvalidInputAction
	}
	var outcome InputDisposition
	err := r.handleInputActions(ctx, nil, control.InputAction{}, now, timeout, &p, &outcome, false)
	return outcome, err
}

// CancelPositionPath consumes only validated, ordered movement envelopes.
// It neither injects nor renews the inbound lease.
func (r *SessionRuntime) CancelPositionPath(ctx context.Context, p control.PointerPath, now func() time.Time, timeout time.Duration) (InputDisposition, error) {
	if p.Count() == 0 || now == nil || timeout <= 0 {
		return InputDispositionRejected, control.ErrInvalidInputAction
	}
	var outcome InputDisposition
	err := r.handleInputActions(ctx, nil, control.InputAction{}, now, timeout, &p, &outcome, true)
	return outcome, err
}

type MotionAnchor interface {
	ReadMotionAnchor(context.Context) (int32, int32, error)
}

func (r *SessionRuntime) MotionAnchor(ctx context.Context, stream control.InputStream, now func() time.Time, timeout time.Duration) (int32, int32, error) {
	if err := r.mu.LockContext(ctx); err != nil {
		return 0, 0, err
	}
	defer r.mu.Unlock()
	port, ok := r.input.(MotionAnchor)
	if !ok || r.control.State != control.StateInboundActive || r.stream != stream || r.pressed.Count() != 0 {
		return 0, 0, ErrRuntimeNotInbound
	}
	x, y, err := port.ReadMotionAnchor(ctx)
	if err != nil {
		return 0, 0, err
	}
	_, _, err = r.inputLivenessLocked(ctx, now, timeout)
	return x, y, err
}

// Only the exact retired stream may acknowledge the last movement range.
func (r *SessionRuntime) ReturnDrained(ctx context.Context, stream control.InputStream) bool {
	if r.mu.LockContext(ctx) != nil {
		return false
	}
	defer r.mu.Unlock()
	return r.control.State == control.StateLocal && r.pressed.Count() == 0 && r.canDrainRetiredLocked() && r.retiredInbound == stream
}
