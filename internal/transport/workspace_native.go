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
	if c.Reader == nil || c.Writer == nil || c.Reader.version != 2 || c.Writer.version != 2 || c.Peer.Validate() != nil || !edge.Valid() || !overlap.Valid() {
		return nil, ErrInvalidFrame
	}
	conn, ok := c.Reader.source.(*tls.Conn)
	if !ok || c.Writer.destination != conn || conn.ConnectionState().NegotiatedProtocol != WorkspaceALPN {
		return nil, ErrPeerAuthentication
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	return authenticatedFrames(conn, c.Reader, c.Writer, c.Peer, edge, overlap), nil
}
