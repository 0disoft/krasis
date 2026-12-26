//go:build workspace_preview

package transport

import (
	"crypto/tls"
	"time"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

// NativeInput transfers the already pinned stream to the native lease
// engine after bilateral term reservation. Keep the v2 frame readers and
// writers and validate the reviewed local edge on every lease request.
func (c WorkspaceChannel) NativeInput(edge control.ScreenEdge, overlap control.EdgeOverlap) (*PeerConnection, error) {
	return c.native(edge, overlap, 2, WorkspaceALPN)
}

// StrictMotionEnd is read after the session and its writers have joined.
// Admission counts include a write interrupted before peer delivery.
func (p *PeerConnection) StrictMotionEnd() (uint64, bool) {
	if p == nil || p.strictOut == nil {
		return 0, false
	}
	select {
	case <-p.writeGate:
		defer func() { p.writeGate <- struct{}{} }()
		return p.strictOut.positions, true
	default:
		return 0, false
	}
}
func (c WorkspaceChannel) NativeStrictInput(edge control.ScreenEdge, overlap control.EdgeOverlap) (*PeerConnection, error) {
	return c.native(edge, overlap, 3, WorkspaceV3ALPN)
}
func (c WorkspaceChannel) native(edge control.ScreenEdge, overlap control.EdgeOverlap, version uint8, protocol string) (*PeerConnection, error) {
	if c.Reader == nil || c.Writer == nil || c.Reader.version != version || c.Writer.version != version || c.Peer.Validate() != nil || !edge.Valid() || !overlap.Valid() {
		return nil, ErrInvalidFrame
	}
	conn, ok := c.Reader.source.(*tls.Conn)
	if !ok || c.Writer.destination != conn || conn.ConnectionState().NegotiatedProtocol != protocol {
		return nil, ErrPeerAuthentication
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	p := authenticatedFrames(conn, c.Reader, c.Writer, c.Peer, edge, overlap)
	if version == 3 {
		p.strictIn, p.strictOut = new(strictCounters), new(strictCounters)
	}
	return p, nil
}

// NativeConfirmedInput is only called after a bilateral entry-confirm decision.
func (c WorkspaceChannel) NativeConfirmedInput(edge control.ScreenEdge, overlap control.EdgeOverlap) (*PeerConnection, error) {
	p, e := c.NativeStrictInput(edge, overlap)
	if e == nil {
		p.entry = &entryConfirmation{closed: make(chan struct{})}
	}
	return p, e
}

func (c WorkspaceChannel) NativeInputV4(edge control.ScreenEdge, overlap control.EdgeOverlap, d v1.Document, cmd v2.Command, motion *PeerConnection) (*PeerConnection, error) {
	if d.Validate() != nil || d.Devices[d.Other()].Key != c.Peer.CertificateSHA256 {
		return nil, ErrPeerAuthentication
	}
	outbound, err := newInputV4Stream(d, cmd, d.Local, d.Other())
	if err != nil {
		return nil, err
	}
	inbound, err := newInputV4Stream(d, cmd, d.Other(), d.Local)
	if err != nil {
		return nil, err
	}
	p, err := c.native(edge, overlap, 4, WorkspaceV4ALPN)
	if err != nil {
		return nil, err
	}
	if motion != nil && (motion.peer != p.peer || motion.connection == p.connection || motion.inputIn == nil || motion.inputOut == nil || motion.inputIn.binding != inbound.binding || motion.inputOut.binding != outbound.binding || motion.motion != nil) {
		return nil, ErrPeerAuthentication
	}
	p.motion = motion
	p.inputIn, p.inputOut = inbound, outbound
	return p, nil
}

func (p *PeerConnection) SeparateMotion() bool { return p.motion != nil }
