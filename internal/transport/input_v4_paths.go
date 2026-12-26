//go:build workspace_preview

package transport

import (
	"context"
	"encoding/binary"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

// Direction bits use the shared TLS roles rather than local send/receive.
type MotionOptions uint64

const (
	SeparatePath MotionOptions = 1 << iota
	listenerMoves
	dialerMoves
	ConfirmEveryClick
	IndependentRelease
	AppliedMotionCredits
	ReplaceMotionPath
	MoveMotionAddress
	PauseMotion
	ConfirmMotionEnd
)

func MotionOffer(listener, replace, readback bool) MotionOptions {
	if !replace {
		return SeparatePath | IndependentRelease
	}
	if readback {
		return SeparatePath | listenerMoves | dialerMoves | ConfirmEveryClick | IndependentRelease | AppliedMotionCredits | ReplaceMotionPath
	}
	if listener {
		return SeparatePath | listenerMoves | ConfirmEveryClick | IndependentRelease | AppliedMotionCredits | ReplaceMotionPath
	}
	return SeparatePath | dialerMoves | ConfirmEveryClick | IndependentRelease | AppliedMotionCredits | ReplaceMotionPath
}
func (o MotionOptions) Directions(listener bool) (send, receive bool) {
	if o&SeparatePath == 0 {
		return false, false
	}
	if listener {
		return o&listenerMoves != 0, o&dialerMoves != 0
	}
	return o&dialerMoves != 0, o&listenerMoves != 0
}

// NegotiateMotion runs on the primary stream both before opening the
// optional path and after its independent pinned handshake. Unknown feature
// bits never enable a local option.
func (c WorkspaceChannel) NegotiateMotion(first bool, offer MotionOptions, ready bool) (MotionOptions, error) {
	if c.Reader == nil || c.Writer == nil || c.Reader.version != 4 || c.Writer.version != 4 || c.Peer.Validate() != nil {
		return 0, ErrInvalidFrame
	}
	var payload [10]byte
	payload[0] = 4
	if ready {
		payload[1] = 1
	}
	binary.BigEndian.PutUint64(payload[2:], uint64(offer))
	send := func() error { return c.Writer.WriteFrame(Frame{Kind: MessageControl, Payload: payload[:]}) }
	if first {
		if err := send(); err != nil {
			return 0, err
		}
	}
	f, err := c.Reader.ReadFrame()
	if err != nil {
		return 0, err
	}
	if f.Kind != MessageControl || len(f.Payload) != len(payload) || f.Payload[0] != 4 || f.Payload[1] != payload[1] {
		return 0, ErrInvalidFrame
	}
	if !first {
		if err = send(); err != nil {
			return 0, err
		}
	}
	common := binary.BigEndian.Uint64(f.Payload[2:]) & binary.BigEndian.Uint64(payload[2:])
	return MotionOptions(common), nil
}

// JoinMotion binds an independently authenticated path to the same
// command and reviewed topology. It cannot start an input session alone.
func (c WorkspaceChannel) JoinMotion(m WorkspaceChannel, a Agreement, first bool, edge control.ScreenEdge, span control.EdgeOverlap, d v1.Document, cmd v2.Command) (*PeerConnection, error) {
	if m.Peer != c.Peer || m.Reader == c.Reader || a.Command != cmd || a.Intent != "session-v4" || a.Phase != "reserved" {
		return nil, ErrPeerAuthentication
	}
	a.Phase = "motion"
	if err := m.AgreeInput(a, first, true); err != nil {
		return nil, err
	}
	p, err := m.NativeInputV4(edge, span, d, cmd, nil)
	if err != nil {
		return nil, err
	}

	return p, nil
}

// EnableMotionRanges is called once, before handing the connection to the
// supervisor and only after both authenticated endpoints agreed on each direction.
func (c *PeerConnection) EnableMotionRanges(send, receive, every, credits bool) {
	if !send && !receive {
		return
	}
	c.entry = &entryConfirmation{closed: make(chan struct{}), v4: c.inputIn, sendOnly: !receive, every: every}
	if credits && receive {
		c.receipts = make(chan receivedMotion, motionSlots)
	}
	if !send {
		return
	}
	w := &motionWriter{interrupt: sync.OnceValue(c.connection.NetConn().Close), queue: make(chan motionPacket, motionWindow), stop: make(chan struct{}), done: make(chan struct{})}
	if credits {
		w.credits = newMotionCredits()
	}
	w.repair = c.repair
	c.ranges = w

	go w.run(func(data []byte) error {
		m := c.currentMotion()
		if every {
			c.entry.mu.Lock()
			c.entry.sentRange = extentOf(data)
			c.entry.mu.Unlock()
		}
		err := m.connection.SetWriteDeadline(time.Now().Add(FrameWriteTimeout))
		if err == nil {
			err = m.writer.WriteFrame(Frame{Kind: MessageInput, Payload: data})
		}
		if err != nil {
			if c.repair != nil && motionDisconnected(err) {
				// The reader of the matching marker initiates repair. Keep
				// only pending, never acknowledged, positions in the ledger.
				m.Close()
				return nil
			}
			// Interrupt the supervisor's reader. Close joins this goroutine, so
			// the worker cannot call the primary Close itself.
			w.interrupt()
		}
		return err
	})
}

// Configure before starting either worker. Reopening is restricted to the
// reviewed peer, group and endpoint of this particular connection.
func (c *PeerConnection) EnablePathReplacement(open func(context.Context, string) (*PeerConnection, error)) {
	ctx, cancel := context.WithCancel(context.Background())
	c.repair = &pathRepair{ctx: ctx, cancel: cancel, open: open, resume: make(chan error, 1), generation: 1}
	c.repair.current.Store(c.motion)
}

// PrepareMotionAddress never delays the first input or retries a rejected address.
func (c *PeerConnection) PrepareMotionAddress(open func(context.Context) *PeerConnection) {
	r := c.repair
	a := &motionAddress{done: make(chan struct{})}
	r.address = a
	in, out := c.inputIn.binding, c.inputOut.binding
	go func() {
		defer close(a.done)
		p := open(r.ctx)
		if p == nil {
			return
		}
		if p.peer != c.peer || p.connection == c.connection || p.connection == c.motion.connection || p.inputIn == nil || p.inputOut == nil || p.inputIn.binding != in || p.inputOut.binding != out {
			p.Close()
			return
		}
		a.candidate.Store(p)
	}()
}

func (c *PeerConnection) MotionAddressVerified() bool {
	return c.repair != nil && c.repair.address != nil && c.repair.address.installed.Load() && c.repair.address.verified.Load()
}

func (c *PeerConnection) EnableMotionPause(notify func(bool), confirmEnd bool) *MotionPause {
	c.pause = &MotionPause{c: c, binding: *c.inputIn, resumed: make(chan struct{}), fence: make(chan InputV4Result, 1), proof: make(chan []byte, 1), echo: make(chan []byte, 1)}
	if confirmEnd {
		c.pause.end = &motionEnd{armed: make(chan ControlCommand, 1), ack: make(chan []byte, 1)}
	}
	c.pause.gate.Notify = notify
	c.ranges.credits.gate = &c.pause.gate
	return c.pause
}
