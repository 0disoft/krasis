package transport

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"

	"sync"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

type PeerConnection struct {
	pause               *MotionPause
	repair              *pathRepair
	receipts            chan receivedMotion
	entry               *entryConfirmation
	strictIn, strictOut *strictCounters
	inputIn, inputOut   *inputV4Stream
	motion              *PeerConnection
	ranges              *motionWriter
	connection          *tls.Conn
	reader              *Reader
	writer              *Writer
	writeGate           chan struct{}
	peer                AuthenticatedPeerContext
	layoutExit          control.ScreenEdge
	overlap             control.EdgeOverlap
	diagnosticID        string
	keepAlivePolicy     string
	ackPolicy           string
	closeOnce           sync.Once
	closeErr            error
}

const FrameWriteTimeout = 2 * time.Second

func (connection *PeerConnection) SupportsInputPreparation() bool {
	return connection.SupportsCursorHeight() || connection != nil && connection.connection != nil && basePeerProtocol(connection.connection.ConnectionState().NegotiatedProtocol) == ALPNInputPreparation
}

func (connection *PeerConnection) SupportsCursorHeight() bool {
	return connection != nil && connection.connection != nil && (connection.layoutExit.Valid() || basePeerProtocol(connection.connection.ConnectionState().NegotiatedProtocol) == ALPNCursorHeight)
}

func NewPeerConnection(ctx context.Context, connection *tls.Conn, anchors ...*x509.Certificate) (*PeerConnection, error) {
	if connection == nil {
		return nil, errors.New("TLS connection is required")
	}
	anchor, err := productKeyAnchor(anchors)
	if err != nil {
		return nil, err
	}
	var peer AuthenticatedPeerContext
	if anchor == nil {
		peer, err = AuthenticatePeerContext(ctx, connection)
	} else {
		if ctx == nil {
			return nil, ErrPeerAuthentication
		}
		err = connection.HandshakeContext(ctx)
		if err == nil {
			state := connection.ConnectionState()
			if !validPeerProtocol(state.NegotiatedProtocol) {
				err = ErrPeerALPN
			} else {
				peer, err = AuthenticateProductKey(state, anchor, time.Now())
			}
		}
	}
	if err != nil {
		return nil, err
	}
	reader, err := NewReader(connection)
	if err != nil {
		return nil, err
	}
	writer, err := NewWriter(connection)
	if err != nil {
		return nil, err
	}
	layoutExit, overlap := peerLayout(basePeerProtocol(connection.ConnectionState().NegotiatedProtocol))
	if peer.Role == AuthenticatedPeerListener {
		layoutExit, overlap = layoutExit.Opposite(), overlap.Reversed()
	}
	return authenticatedFrames(connection, reader, writer, peer, layoutExit, overlap), nil
}

func authenticatedFrames(connection *tls.Conn, reader *Reader, writer *Writer, peer AuthenticatedPeerContext, layoutExit control.ScreenEdge, overlap control.EdgeOverlap) *PeerConnection {
	writeGate := make(chan struct{}, 1)
	writeGate <- struct{}{}
	state := connection.ConnectionState()
	var diagnosticID string
	if material, err := state.ExportKeyingMaterial("krasis/diagnostic-correlation/v1", nil, 32); err == nil {
		digest := sha256.Sum256(material)
		clear(material)
		diagnosticID = hex.EncodeToString(digest[:])
	}
	return &PeerConnection{connection: connection, reader: reader, writer: writer, writeGate: writeGate, peer: peer, layoutExit: layoutExit, overlap: overlap, diagnosticID: diagnosticID, keepAlivePolicy: configureConnectionKeepAlive(connection.NetConn()), ackPolicy: configureConnectionACK(connection.NetConn())}
}

// DiagnosticID is a label-specific digest shared only by this TLS connection.
// It is neither an identity credential nor exported TLS key material.
func (connection *PeerConnection) DiagnosticID() string {
	if connection == nil {
		return ""
	}
	return connection.diagnosticID
}

func (connection *PeerConnection) AuthenticatedPeer() (AuthenticatedPeerContext, error) {
	if connection == nil {
		return AuthenticatedPeerContext{}, errors.New("peer connection is not initialized")
	}
	if err := connection.peer.Validate(); err != nil {
		return AuthenticatedPeerContext{}, err
	}
	return connection.peer, nil
}

func (connection *PeerConnection) ReadFrame() (Frame, error) {
	if connection == nil || connection.reader == nil {
		return Frame{}, errors.New("peer connection is not initialized")
	}
	var frame Frame
	var err error
	for {
		if r := connection.repair; r != nil && r.waiting {
			select {
			case <-r.ctx.Done():
				return Frame{}, r.ctx.Err()
			case err = <-r.resume:
				if err != nil {
					return Frame{}, err
				}
			}
			r.waiting = false
			frame = Frame{Kind: MessageInput, Payload: []byte{4}}
			break
		}
		frame, err = connection.readPrimary()
		if err != nil || connection.entry == nil {
			break
		}
		if p := connection.pause; p != nil {
			if frame.Kind == MessageControl && len(frame.Payload) > 0 && frame.Payload[0] == endTag {
				f, e := p.readEnd(frame.Payload)
				if e != nil || f.Kind == MessageMotionEnd {
					return f, e
				}
				continue
			}
			if frame.Kind == MessageControl && len(frame.Payload) > 0 && frame.Payload[0] == pauseTag {
				f, e := p.handle(frame.Payload)
				if e != nil || f.Kind == MessageMotionFence {
					return f, e
				}
				continue
			}
			if p.gate.Paused() && frame.Kind == MessageControl && (len(frame.Payload) == 0 || frame.Payload[0] != 0xf4) {
				return Frame{}, ErrInvalidFrame
			}
		}
		if connection.ranges != nil && connection.ranges.credits != nil && frame.Kind == MessageControl && len(frame.Payload) > 0 && frame.Payload[0] == 0xf4 {
			if e := connection.ranges.credits.accept(frame, time.Now()); e != nil {
				return Frame{}, e
			}
			if e := connection.addressReceipt(frame); e != nil {
				return Frame{}, e
			}
			continue
		}
		if r := connection.repair; r != nil && r.address != nil && frame.Kind == MessageControl && len(frame.Payload) > 0 && frame.Payload[0] == addressTag {
			if e := connection.switchAddress(frame.Payload); e != nil {
				return Frame{}, e
			}
			continue
		}
		if connection.repair != nil && frame.Kind == MessageControl && len(frame.Payload) > 0 && frame.Payload[0] == repairTag {
			if e := connection.answerRepair(frame); e != nil {
				return Frame{}, e
			}
			continue
		}
		var counters strictCounters
		if connection.strictIn != nil {
			counters = *connection.strictIn
		}
		consumed, e := connection.entry.receive(&frame, counters)
		if e != nil {
			return Frame{}, e
		}
		if !consumed {
			break
		}
	}
	if err == nil && connection.inputIn != nil && frame.Kind == MessageInput {
		// The marker keeps exact ordering in v4.0. Never consume a movement
		// stream record without its matching place in the control stream.
		marker := len(frame.Payload) == 1 && frame.Payload[0] == 4
		if marker {
			if connection.motion == nil {
				return Frame{}, ErrInvalidFrame
			}
			m := connection.currentMotion()
			if err = m.connection.SetReadDeadline(time.Now().Add(FrameWriteTimeout)); err == nil {
				frame, err = m.reader.ReadFrame()
			}
			if err != nil {
				if connection.repair != nil && connection.receipts != nil && motionDisconnected(err) && !connection.repair.retrying {
					connection.repair.waiting = true
					connection.repair.retrying = true
					return Frame{Kind: MessageMotionLost}, nil
				}
				return Frame{}, err
			}
			if connection.repair != nil {
				connection.repair.retrying = false
			}
			if frame.Kind != MessageInput {
				return Frame{}, ErrInvalidFrame
			}
			if connection.entry != nil && !connection.entry.sendOnly {
				return connection.readMotionRange(frame)
			}
		}
		prev := *connection.inputIn
		frame.Payload, err = connection.inputIn.decode(frame.Payload)
		if err == nil && (connection.motion != nil && connection.inputIn.position != prev.position) != marker {
			return Frame{}, ErrInvalidFrame
		}
		if err != nil {
			return Frame{}, err
		}
	}
	if err == nil && connection.strictIn != nil && frame.Kind == MessageInput {
		frame.Payload, err = connection.strictIn.decode(frame.Payload)
		if err != nil {
			return Frame{}, err
		}
	}
	if err == nil {
		err = connection.checkControlLayout(frame, false)
		if err != nil {
			return Frame{}, err
		}
	}
	return frame, err
}

// Validate direction while the frame still belongs to this authenticated
// connection, before dispatch to native input or an outbound lease mutation.
func (connection *PeerConnection) checkControlLayout(frame Frame, sending bool) error {
	if frame.Kind != MessageControl || len(frame.Payload) == 0 {
		return nil
	}
	if frame.Payload[0] == 5 && !connection.SupportsCursorHeight() {
		return ErrUnsupportedControlPayload
	}
	if len(frame.Payload) < controlHeaderSize {
		return nil
	}
	kind := ControlCommandKind(frame.Payload[1])
	if connection.overlap.Enabled() && (kind == ControlLeaseRequest || kind == ControlLeaseRevoke && frame.Payload[0] == 5) {
		if frame.Payload[0] != 5 || len(frame.Payload) < controlHeaderSize+4 {
			return ErrUnsupportedControlPayload
		}
		span := connection.overlap.Remote
		if sending {
			span = connection.overlap.Local
		}
		if !span.Contains(control.EdgeHeight(binary.BigEndian.Uint32(frame.Payload[8:12]))) {
			return ErrUnsupportedControlPayload
		}
	}
	if kind != ControlLeaseRequest {
		return nil
	}
	edge, err := decodeControlEdge(frame.Payload[5])
	if err != nil {
		return err
	}
	want := connection.layoutExit
	if !sending {
		want = want.Opposite()
	}
	if want.Valid() && edge != want || !want.Valid() && edge.Vertical() {
		return ErrUnsupportedControlPayload
	}
	return nil
}

// SetReadProgressObserver is configured before the session reader starts.
func (connection *PeerConnection) SetReadProgressObserver(observer func(int, time.Time)) {
	if connection != nil && connection.reader != nil {
		connection.reader.SetReadProgressObserver(observer)
	}
}

func (connection *PeerConnection) SetReadDetailObserver(observer func(int, time.Time)) bool {
	return connection != nil && connection.reader.SetReadDetailObserver(observer)
}

func (connection *PeerConnection) WriteFrameContext(ctx context.Context, frame Frame) error {
	return connection.writeFrameContext(ctx, frame, nil)
}

func (connection *PeerConnection) writeFrameContext(ctx context.Context, frame Frame, receipt *InputV4Result) error {
	started := time.Now()
	var admitted time.Time
	failure := func(phase string, cause error) error {
		value := &FrameWriteFailure{Phase: phase, Kind: frame.Kind, Cause: cause, Wait: time.Since(started)}
		if !admitted.IsZero() {
			value.Wait = admitted.Sub(started)
			value.IO = time.Since(admitted)
		}
		return value
	}
	if connection == nil || connection.writer == nil || connection.connection == nil || connection.writeGate == nil {
		return errors.New("peer connection is not initialized")
	}
	if ctx == nil {
		return errors.New("write context is required")
	}
	if err := connection.checkControlLayout(frame, true); err != nil {
		return failure("admission", err)
	}
	if err := ctx.Err(); err != nil {
		return failure("admission", err)
	}
	ctx, cancel := context.WithTimeout(ctx, FrameWriteTimeout)
	defer cancel()
	select {
	case <-ctx.Done():
		return failure("admission", ctx.Err())
	case <-connection.writeGate:
	}
	defer func() { connection.writeGate <- struct{}{} }()
	if err := ctx.Err(); err != nil {
		return failure("admission", err)
	}
	if connection.ranges != nil && frame.Kind != MessageInput {
		connection.ranges.contiguous = false
	}
	if connection.inputOut != nil && frame.Kind == MessageInput {
		next := *connection.inputOut
		data, e := next.encode(frame.Payload)
		if e != nil {
			return failure("admission", e)
		}
		frame.Payload = data
		admitted = time.Now()
		if connection.motion != nil && next.position != connection.inputOut.position {
			if e = connection.writeLocked(ctx, Frame{Kind: MessageInput, Payload: []byte{4}}, &admitted, failure); e != nil {
				return e
			}
			if connection.ranges != nil {
				e = connection.ranges.offer(ctx, data, next.entry != connection.inputOut.entry)
			} else {
				e = connection.currentMotion().writeLocked(ctx, frame, &admitted, failure)
			}
			if e != nil {
				connection.Close()
				return e
			}
		} else {
			if connection.ranges != nil {
				connection.ranges.contiguous = false
				if e = connection.entry.beforeClick(ctx, data, func(probe Frame) error { return connection.writeLocked(ctx, probe, &admitted, failure) }); e != nil {
					connection.Close()
					return failure("confirmation", e)
				}
			}
			if e = connection.writeLocked(ctx, frame, &admitted, failure); e != nil {
				return e
			}
		}
		*connection.inputOut = next
		return nil
	}
	if connection.strictOut != nil && frame.Kind == MessageInput {
		data, e := connection.strictOut.encode(frame.Payload)
		if e != nil {
			return failure("admission", e)
		}
		frame.Payload = data
	}
	admitted = time.Now()
	if connection.entry != nil && frame.Kind == MessageInput {
		if err := connection.entry.beforeClick(ctx, frame.Payload, func(probe Frame) error {
			return connection.writeLocked(ctx, probe, &admitted, failure)
		}); err != nil {
			_ = connection.Close()
			return failure("confirmation", err)
		}
	}
	err := connection.writeLocked(ctx, frame, &admitted, failure)
	// Publish the placement before returning the gate. The peer can propose
	// an address change as soon as the receipt reaches its primary reader.
	if err == nil && receipt != nil && connection.repair != nil && receipt.Outcome != InputCancel {
		connection.repair.applied.Store(receipt.Last)
		connection.repair.address.applied(receipt.Path)
	}
	return err
}
func (connection *PeerConnection) writeLocked(ctx context.Context, frame Frame, admitted *time.Time, failure func(string, error) error) error {
	deadline, hasDeadline := ctx.Deadline()
	if hasDeadline {
		if err := connection.connection.SetWriteDeadline(deadline); err != nil {
			_ = connection.Close()
			return failure("deadline", err)
		}
	}
	finishWrite := interruptWriteOnCancel(ctx, connection.connection)
	expiredBeforeWrite := false
	err := connection.writer.writeFrame(frame, func() error {
		// Native deadline setup, encoding or scheduling may consume the budget
		// after writeGate admission. An untouched TLS stream remains reusable.
		cause := ctx.Err()
		if cause == nil && hasDeadline && !time.Now().Before(deadline) {
			cause = context.DeadlineExceeded
		}
		if cause != nil {
			expiredBeforeWrite = true
		}
		return cause
	})
	finishWrite()
	if expiredBeforeWrite {
		*admitted = time.Time{}
		return failure("admission", err)
	}
	if err != nil {
		// Failed TLS writes cannot be reused. Close the socket directly rather
		// than spending another TLS close-notify timeout on an unusable stream.
		_ = connection.Close()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return failure("io", errors.Join(ctxErr, err))
		}
		return failure("io", err)
	}
	return err
}

// The caller holds writeGate until this cleanup returns. AfterFunc's stop alone
// does not join a callback that has already started.
func interruptWriteOnCancel(ctx context.Context, connection interface{ SetWriteDeadline(time.Time) error }) func() {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		_ = connection.SetWriteDeadline(time.Now())
	})
	return func() {
		if !stop() {
			<-done
		}
		_ = connection.SetWriteDeadline(time.Time{})
	}
}

func (connection *PeerConnection) Close() error {
	if connection == nil || connection.connection == nil {
		return nil
	}
	// Session teardown must interrupt I/O without waiting for the peer to read
	// TLS close_notify (tls.Conn.Close can spend another five seconds on it).
	// User-stop intent is carried by the bounded MessageDisconnect write before
	// this terminal close; transport EOF never authorizes a successful operation.
	connection.closeOnce.Do(func() {
		if connection.repair != nil {
			connection.repair.cancel()
			if a := connection.repair.address; a != nil {
				<-a.done
				a.discard()
			}
		}
		if connection.entry != nil && connection.entry.closed != nil {
			close(connection.entry.closed)
		}
		if connection.ranges != nil {
			close(connection.ranges.stop)
			connection.closeErr = connection.ranges.interrupt()
		} else {
			connection.closeErr = connection.connection.NetConn().Close()
		}
		if connection.motion != nil {
			// Interrupt a blocked motion write before waiting for the
			// replacement lock. A concurrent install may have won already.
			current := connection.currentMotion()
			connection.closeErr = errors.Join(connection.closeErr, current.Close())
			if r := connection.repair; r != nil {
				r.mu.Lock()
				if latest := r.current.Load(); latest != current {
					connection.closeErr = errors.Join(connection.closeErr, latest.Close())
				}
				r.mu.Unlock()
			}
			if connection.ranges != nil {
				<-connection.ranges.done
			}
		}
	})
	return connection.closeErr
}
