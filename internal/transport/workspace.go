package transport

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"net"
	"time"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

const WorkspaceALPN = "krasis/2"

// WorkspaceChannel accepts verified chains or explicit product pins. Authentication
// alone never grants control. Callers must separately authorize each binding.
type WorkspaceChannel struct {
	Peer   AuthenticatedPeerContext
	Reader *Reader
	Writer *Writer
}

func NewWorkspaceChannel(ctx context.Context, conn *tls.Conn) (WorkspaceChannel, error) {
	peer, err := authenticateProtocol(ctx, conn, func(protocol string) bool { return protocol == WorkspaceALPN })
	if err != nil {
		return WorkspaceChannel{}, err
	}
	if conn.ConnectionState().DidResume {
		return WorkspaceChannel{}, ErrPeerAuthentication
	}
	return workspaceChannel(conn, peer), nil
}

// OpenPinnedWorkspace performs a fresh handshake using the product's paired
// role anchor, including when the live leaf has renewed. The caller owns raw.
func OpenPinnedWorkspace(ctx context.Context, raw net.Conn, local func() (tls.Certificate, error), anchor *x509.Certificate, listener bool, authorize func() error) (WorkspaceChannel, error) {
	return openPinned(ctx, raw, local, anchor, listener, authorize, WorkspaceALPN)
}

const WorkspaceV4ALPN = "krasis/4"

func OpenPinnedWorkspaceV4(ctx context.Context, raw net.Conn, local func() (tls.Certificate, error), anchor *x509.Certificate, listener bool, authorize func() error) (WorkspaceChannel, error) {
	return openPinned(ctx, raw, local, anchor, listener, authorize, WorkspaceV4ALPN)
}

const WorkspaceV3ALPN = "krasis/3"

func OpenPinnedWorkspaceV3(ctx context.Context, raw net.Conn, local func() (tls.Certificate, error), anchor *x509.Certificate, listener bool, authorize func() error) (WorkspaceChannel, error) {
	return openPinned(ctx, raw, local, anchor, listener, authorize, WorkspaceV3ALPN)
}
func openPinned(ctx context.Context, raw net.Conn, local func() (tls.Certificate, error), anchor *x509.Certificate, listener bool, authorize func() error, protocol string) (WorkspaceChannel, error) {
	if ctx == nil || raw == nil {
		return WorkspaceChannel{}, ErrPeerAuthentication
	}
	pin, err := CloneProductKeyAnchor(anchor)
	if err != nil {
		return WorkspaceChannel{}, err
	}
	cfg, err := NewProductKeyTLSConfig(local, pin, listener, authorize)
	if err != nil {
		return WorkspaceChannel{}, err
	}
	cfg.NextProtos = []string{protocol}
	wrap := tls.Client
	if listener {
		wrap = tls.Server
	}
	conn := wrap(raw, cfg)
	if err = conn.HandshakeContext(ctx); err != nil {
		return WorkspaceChannel{}, err
	}
	state := conn.ConnectionState()
	if state.NegotiatedProtocol != protocol {
		return WorkspaceChannel{}, ErrPeerALPN
	}
	peer, err := AuthenticateProductKey(state, pin, time.Now())
	if err != nil {
		return WorkspaceChannel{}, err
	}
	if err = authorize(); err != nil {
		return WorkspaceChannel{}, err
	}
	ch := workspaceChannel(conn, peer)
	if protocol == WorkspaceV4ALPN {
		ch.Reader.version, ch.Writer.version = 4, 4
	} else if protocol == WorkspaceV3ALPN {
		ch.Reader.version, ch.Writer.version = 3, 3
	}
	return ch, nil
}
func workspaceChannel(conn *tls.Conn, peer AuthenticatedPeerContext) WorkspaceChannel {
	r, _ := NewReader(conn)
	w, _ := NewWriter(conn)
	r.version, w.version = 2, 2
	return WorkspaceChannel{peer, r, w}
}

// WorkspaceControl has a single canonical JSON representation. Comparing the
// wire bytes also rejects duplicate, unknown, case-folded and trailing fields.
type WorkspaceControl struct {
	Version int        `json:"version"`
	Kind    string     `json:"kind"`
	Binding v1.Binding `json:"binding"`
}

func (m WorkspaceControl) Frame() (Frame, error) {
	if m.Version != 4 || !m.Binding.Valid() {
		return Frame{}, ErrInvalidFrame
	}
	switch m.Kind {
	case "prepare", "ready", "entered", "commit", "release", "released", "renew":
	default:
		return Frame{}, ErrInvalidFrame
	}
	data, err := json.Marshal(m)
	return Frame{Kind: MessageControl, Payload: data}, err
}
func DecodeWorkspaceControl(f Frame) (WorkspaceControl, error) {
	var m WorkspaceControl
	if f.Kind != MessageControl || len(f.Payload) > 2048 || json.Unmarshal(f.Payload, &m) != nil {
		return WorkspaceControl{}, ErrInvalidFrame
	}
	encoded, err := m.Frame()
	if err != nil || !bytes.Equal(encoded.Payload, f.Payload) {
		return WorkspaceControl{}, ErrInvalidFrame
	}
	return m, nil
}

// PreparedInput caches only the codec. It exposes no input operations,
// stream, queue or authority. The owner must independently verify commit.
type PreparedInput struct {
	binding v1.Binding
	peer    AuthenticatedPeerContext
	codec   InputContext
}

func PrepareInput(b v1.Binding, peer AuthenticatedPeerContext) (*PreparedInput, error) {
	if peer.Validate() != nil {
		return nil, ErrPeerAuthentication
	}
	codec, err := NewInputContext(b)
	if err != nil {
		return nil, err
	}
	return &PreparedInput{binding: b, peer: peer, codec: codec}, nil
}

func (p *PreparedInput) Matches(b v1.Binding, peer AuthenticatedPeerContext) bool {
	return p != nil && p.codec.valid && p.binding == b && p.peer == peer
}

// AfterCommit compares the full binding and authenticated role and pin.
// A nil preparation is the ordinary post-commit construction path.
func (p *PreparedInput) AfterCommit(b v1.Binding, peer AuthenticatedPeerContext) (InputContext, error) {
	if p == nil {
		return NewInputContext(b)
	}
	if !p.Matches(b, peer) {
		return InputContext{}, ErrInvalidFrame
	}
	return p.codec, nil
}

// InputContext is derived once per lease. Its reference is a
// discriminator, never a credential or a substitute for sequence validation.
type InputContext struct {
	ref   [16]byte
	valid bool
}

func NewInputContext(b v1.Binding) (InputContext, error) {
	if !b.Valid() {
		return InputContext{}, ErrInvalidFrame
	}
	return InputContext{b.Reference(), true}, nil
}
func (ctx InputContext) Encode(seq uint64, a control.InputAction) (Frame, error) {
	if !ctx.valid || seq == 0 || a.Validate() != nil {
		return Frame{}, ErrInvalidFrame
	}
	p := make([]byte, 38)
	p[0], p[1] = 2, encodeInputActionKind(a.Kind)
	copy(p[2:18], ctx.ref[:])
	binary.BigEndian.PutUint64(p[18:], seq)
	binary.BigEndian.PutUint32(p[26:], a.Code)
	binary.BigEndian.PutUint32(p[30:], uint32(a.DeltaX))
	binary.BigEndian.PutUint32(p[34:], uint32(a.DeltaY))
	return Frame{Kind: MessageInput, Payload: p}, nil
}
func (ctx InputContext) Decode(f Frame) (uint64, control.InputAction, error) {
	p := f.Payload
	if !ctx.valid || f.Kind != MessageInput || len(p) != 38 || p[0] != 2 || !bytes.Equal(p[2:18], ctx.ref[:]) {
		return 0, control.InputAction{}, ErrInvalidFrame
	}
	k, ok := decodeInputActionKind(p[1])
	seq := binary.BigEndian.Uint64(p[18:])
	a := control.InputAction{Kind: k, Code: binary.BigEndian.Uint32(p[26:]), DeltaX: int32(binary.BigEndian.Uint32(p[30:])), DeltaY: int32(binary.BigEndian.Uint32(p[34:]))}
	if !ok || seq == 0 || a.Validate() != nil {
		return 0, control.InputAction{}, ErrInvalidFrame
	}
	return seq, a, nil
}
