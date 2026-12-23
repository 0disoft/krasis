package peer

import (
	"context"
	"crypto/rand"
	"errors"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

// The ordered reader handles these frames after the preceding revoke. They
// never reach a lease observer, even if a new grant races the reply.
type linkCheck struct{ pending atomic.Pointer[linkChallenge] }
type linkChallenge struct {
	token [16]byte
	reply chan time.Time
}

func (c *SessionWriteCoordinator) SupportsLinkCheck() bool { return c.check != nil }

func linkFrame(kind byte, token [16]byte) transport.Frame {
	p := append([]byte{transport.HeartbeatPayloadVersion, 16, kind, 0}, token[:]...)
	return transport.Frame{Kind: transport.MessageHeartbeat, Payload: p}
}

func (c *SessionWriteCoordinator) handleLinkCheck(ctx context.Context, p []byte) error {
	if len(p) != 20 || p[0] != transport.HeartbeatPayloadVersion || p[1] != 16 || p[3] != 0 {
		return transport.ErrInvalidHeartbeatPayload
	}
	token := [16]byte(p[4:])
	switch p[2] {
	case 1:
		return c.Execute(ctx, func(w FrameWriter) error { return w.WriteFrameContext(ctx, linkFrame(2, token)) })
	case 2:
		q := c.check.pending.Load()
		if q == nil || q.token != token || !c.check.pending.CompareAndSwap(q, nil) {
			return transport.ErrInvalidHeartbeatPayload
		}
		q.reply <- time.Now()
		return nil
	default:
		return transport.ErrInvalidHeartbeatPayload
	}
}

// Only the liveness owner starts a check. A nil channel means newer progress
// won before the exact watch could be sealed. No gate is held waiting for a reply.
func (r *ReturnController) CheckSilentInbound(ctx context.Context, watch application.LeaseWatch) (<-chan time.Time, error) {
	c := r.Coordinator
	if c.check == nil || watch.State != control.StateInboundActive || watch.Sealed {
		return nil, nil
	}
	s, err := r.Runtime.SnapshotContext(ctx)
	if err != nil {
		return nil, err
	}
	if !s.HasStream || s.Control.SessionID != watch.SessionID {
		return nil, nil
	}
	id := application.LeaseIdentity{SessionID: s.Control.SessionID, LeaseID: s.Control.LeaseID, Epoch: s.InputStream.Epoch}
	err = r.revoke(ctx, control.ReturnIntent{SessionID: id.SessionID, Epoch: id.Epoch}, &id, &watch)
	if errors.Is(err, application.ErrStaleReturnIntent) || errors.Is(err, application.ErrRuntimeNotInbound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	q := &linkChallenge{reply: make(chan time.Time, 1)}
	rand.Read(q.token[:])
	err = c.Execute(ctx, func(w FrameWriter) error {
		if !c.check.pending.CompareAndSwap(nil, q) {
			return ErrPeerLivenessExpired
		}
		return w.WriteFrameContext(ctx, linkFrame(1, q.token))
	})
	if err != nil {
		c.check.pending.CompareAndSwap(q, nil)
		return nil, err
	}
	return q.reply, nil
}
