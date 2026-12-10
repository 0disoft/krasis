package transport

import (
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestDualMonitorPreviewKeepsExistingProtocolAndRefusesTwoBases(t *testing.T) {
	for _, test := range []struct {
		name                   string
		serverDual, clientDual bool
		vertical               bool
	}{
		{name: "preview-listener", serverDual: true},
		{name: "preview-connector", clientDual: true},
		{name: "vertical-preview", clientDual: true, vertical: true},
		{name: "both-dual", serverDual: true, clientDual: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newTLSFixture(t)
			server := mustServerTLSConfig(t, f.serverIdentity, f.roots)
			client := mustClientTLSConfig(t, f.clientIdentity, f.roots, f.serverName)
			EnableCursorHeight(server)
			EnableCursorHeight(client)
			if test.vertical {
				EnableVerticalLayout(server, control.ScreenEdgeTop, true)
				EnableVerticalLayout(client, control.ScreenEdgeBottom, false)
			}
			if test.serverDual {
				LimitDualMonitorPreview(server, true)
			}
			if test.clientDual {
				LimitDualMonitorPreview(client, false)
			}
			a, b := openTLSPair(t, server, client)
			accept, connect, se, ce := authenticateConnectionPair(t, a, b)
			if test.serverDual && test.clientDual {
				if accept != nil || connect != nil || se == nil || ce == nil {
					t.Fatal("two base PCs negotiated input", se, ce)
				}
				return
			}
			if se != nil || ce != nil || !accept.SupportsCursorHeight() || !connect.SupportsCursorHeight() {
				t.Fatal("preview changed the paired control protocol", se, ce)
			}
		})
	}
}
