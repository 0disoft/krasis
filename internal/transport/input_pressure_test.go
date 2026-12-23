package transport

import (
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestInputPressureRequiresBilateralNegotiation(t *testing.T) {
	for _, vertical := range []bool{false, true} {
		for mode := 0; mode < 4; mode++ {
			f := newTLSFixture(t)
			sc := mustServerTLSConfig(t, f.serverIdentity, f.roots)
			cc := mustClientTLSConfig(t, f.clientIdentity, f.roots, f.serverName)
			EnableCursorHeight(sc)
			EnableCursorHeight(cc)
			if vertical {
				EnableVerticalLayout(sc, control.ScreenEdgeTop, true)
				EnableVerticalLayout(cc, control.ScreenEdgeBottom, false)
			}
			if mode&1 != 0 {
				EnableInputPressure(sc)
			}
			if mode&2 != 0 {
				EnableInputPressure(cc)
			}
			s, c := openTLSPair(t, sc, cc)
			server, client, se, ce := authenticateConnectionPair(t, s, c)
			if se != nil || ce != nil {
				t.Fatal(se, ce)
			}
			for _, conn := range []*PeerConnection{server, client} {
				if conn.SupportsInputPressure() != (mode == 3) || !conn.SupportsInputPreparation() || !conn.SupportsCursorHeight() {
					t.Fatal("capability mismatch", mode, vertical)
				}
			}
			if vertical && (server.layoutExit != control.ScreenEdgeTop || client.layoutExit != control.ScreenEdgeBottom) {
				t.Fatal("lost layout")
			}
		}
	}
}

func TestInputPressureDoesNotAcceptOtherHeartbeatFlags(t *testing.T) {
	payload, err := EncodeHeartbeatPayload("active")
	if err != nil {
		t.Fatal(err)
	}
	MarkInputPressure(payload)
	if _, err := DecodeHeartbeatPayload(payload); err == nil {
		t.Fatal("legacy reader accepted pressure")
	}
	if !TakeInputPressure(payload) {
		t.Fatal("missing flag")
	}
	if id, err := DecodeHeartbeatPayload(payload); err != nil || id != "active" {
		t.Fatal(id, err)
	}
	payload[3] = 3
	TakeInputPressure(payload)
	if _, err := DecodeHeartbeatPayload(payload); err == nil {
		t.Fatal("unexpected flag accepted")
	}
}

func TestLinkChecksFallBackToPressureOnlyPeer(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		f := newTLSFixture(t)
		sc := mustServerTLSConfig(t, f.serverIdentity, f.roots)
		cc := mustClientTLSConfig(t, f.clientIdentity, f.roots, f.serverName)
		EnableCursorHeight(sc)
		EnableCursorHeight(cc)
		EnableInputPressure(sc)
		EnableInputPressure(cc)
		if legacy {
			cc.NextProtos = cc.NextProtos[1:]
		}
		s, c := openTLSPair(t, sc, cc)
		server, client, se, ce := authenticateConnectionPair(t, s, c)
		if se != nil || ce != nil {
			t.Fatal(se, ce)
		}
		for _, pc := range []*PeerConnection{server, client} {
			if pc.SupportsLinkCheck() == legacy || !pc.SupportsCursorHeight() || !pc.SupportsInputPressure() {
				t.Fatal("wrong capabilities", legacy)
			}
		}
	}
}
