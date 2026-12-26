//go:build workspace_preview

package transport

import (
	"crypto/tls"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

// NativeInput transfers the already pinned stream to the native lease
// engine after bilateral term reservation. Keep the v2 frame readers and
// writers and validate the reviewed local edge on every lease request.
func (c WorkspaceChannel) NativeInput(edge control.ScreenEdge, overlap control.EdgeOverlap) (*PeerConnection, error) {
	return c.native(edge, overlap, 2, WorkspaceALPN)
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
