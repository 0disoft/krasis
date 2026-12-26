//go:build workspace_preview

package transport

import (
	"encoding/binary"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

// NegotiateMotion runs on the primary stream both before opening the
// optional path and after its independent pinned handshake. Unknown feature
// bits never enable a local option.
func (c WorkspaceChannel) NegotiateMotion(first, offer, ready bool) (bool, error) {
	if c.Reader == nil || c.Writer == nil || c.Reader.version != 4 || c.Writer.version != 4 || c.Peer.Validate() != nil {
		return false, ErrInvalidFrame
	}
	var payload [10]byte
	payload[0] = 4
	if ready {
		payload[1] = 1
	}
	if offer {
		binary.BigEndian.PutUint64(payload[2:], 1)
	}
	send := func() error { return c.Writer.WriteFrame(Frame{Kind: MessageControl, Payload: payload[:]}) }
	if first {
		if err := send(); err != nil {
			return false, err
		}
	}
	f, err := c.Reader.ReadFrame()
	if err != nil {
		return false, err
	}
	if f.Kind != MessageControl || len(f.Payload) != len(payload) || f.Payload[0] != 4 || f.Payload[1] != payload[1] {
		return false, ErrInvalidFrame
	}
	if !first {
		if err = send(); err != nil {
			return false, err
		}
	}
	return offer && binary.BigEndian.Uint64(f.Payload[2:])&1 != 0, nil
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
