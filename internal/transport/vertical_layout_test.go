package transport

import (
	"errors"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestVerticalLayoutAuthenticatesOnlyComplementaryEndpoints(t *testing.T) {
	for _, edges := range [][2]control.ScreenEdge{
		{control.ScreenEdgeTop, control.ScreenEdgeBottom},
		{control.ScreenEdgeBottom, control.ScreenEdgeTop},
		{control.ScreenEdgeTop, control.ScreenEdgeTop},
		{control.ScreenEdgeBottom, control.ScreenEdgeLeft},
		{control.ScreenEdgeRight, control.ScreenEdgeTop},
		{control.ScreenEdgeRight, control.ScreenEdgeLeft},
	} {
		t.Run(string(edges[0])+string(edges[1]), func(t *testing.T) {
			f := newTLSFixture(t)
			serverConfig := mustServerTLSConfig(t, f.serverIdentity, f.roots)
			clientConfig := mustClientTLSConfig(t, f.clientIdentity, f.roots, f.serverName)
			EnableCursorHeight(serverConfig) // The same options an older agent advertises.
			EnableCursorHeight(clientConfig)
			EnableVerticalLayout(serverConfig, edges[0], true)
			EnableVerticalLayout(clientConfig, edges[1], false)
			a, b := openTLSPair(t, serverConfig, clientConfig)
			server, client, se, ce := authenticateConnectionPair(t, a, b)
			vertical := edges[0].Vertical() && edges[0].Opposite() == edges[1]
			if !vertical && (edges[0].Vertical() || edges[1].Vertical()) {
				if server != nil || client != nil || se == nil || ce == nil {
					t.Fatal("mismatched sides attempted a fallback", se, ce)
				}
				return
			}
			if se != nil || ce != nil {
				t.Fatal(se, ce)
			}
			if !server.SupportsCursorHeight() || !client.SupportsCursorHeight() {
				t.Fatal("matching layout lost normalized placement")
			}
			check := func(from, to *PeerConnection, edge control.ScreenEdge) {
				t.Helper()
				command := ControlCommand{Kind: ControlLeaseRequest, SessionID: "s", Epoch: "e", Edge: edge, Height: 32769}
				data, err := EncodeControlPayload(command)
				if err != nil {
					t.Fatal(err)
				}
				frame := Frame{Kind: MessageControl, Payload: data}
				done := make(chan error, 1)
				go func() { done <- from.WriteFrameContext(t.Context(), frame) }()
				got, err := to.ReadFrame()
				if send := <-done; err != nil || send != nil {
					t.Fatal(err, send)
				}
				request, err := DecodeControlPayload(got.Payload)
				if err != nil || request != command {
					t.Fatal(request, err)
				}
			}
			check(server, client, edges[0])
			check(client, server, edges[1])
			wrong := control.ScreenEdgeTop
			if vertical {
				wrong = control.ScreenEdgeRight
			}
			payload, err := EncodeControlPayload(ControlCommand{Kind: ControlLeaseRequest, SessionID: "s", Epoch: "e", Edge: wrong})
			if err != nil {
				t.Fatal(err)
			}
			frame := Frame{Kind: MessageControl, Payload: payload}
			if err := server.WriteFrameContext(t.Context(), frame); !errors.Is(err, ErrUnsupportedControlPayload) {
				t.Fatal("unnegotiated geometry could be written", err)
			}
			if err := client.checkControlLayout(frame, false); !errors.Is(err, ErrUnsupportedControlPayload) {
				t.Fatal("unnegotiated geometry could be received", err)
			}
		})
	}
}
