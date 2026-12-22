package residentagent

import (
	"context"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/transport"
)

func TestProductDialWorkspaceRoute(t *testing.T) {
	const preferred = "127.0.0.2:4242"
	for _, mode := range []string{"preferred", "wrong-peer", "path-change", "wrong-port", "primary"} {
		t.Run(mode, func(t *testing.T) {
			f := newProductDialFixture()
			var recorded string
			var rev uint64
			f.source.pathRevision = func() uint64 { return rev }
			f.source.route = func() (string, func(string)) {
				hint := preferred
				if mode == "wrong-port" {
					hint = "127.0.0.2:1111"
				}
				if mode == "primary" {
					hint = ""
				}
				return hint, func(address string) { recorded = address }
			}
			if mode == "wrong-peer" {
				f.connection.authenticate = func() (transport.AuthenticatedPeerContext, error) {
					return transport.AuthenticatedPeerContext{Role: transport.AuthenticatedPeerListener}, nil
				}
			}
			if mode == "path-change" {
				f.at = func(stage string, _ context.Context) {
					if stage == "authenticate" {
						rev++
					}
				}
			}
			if mode == "primary" {
				f.options.dial = func(context.Context, string, time.Duration) (agent.Connection, error) { return f.connection, nil }
			}
			conn, err := f.source.next(context.Background(), f.options)
			if mode == "wrong-peer" {
				if err == nil || conn != nil || f.connection.closes != 1 || f.saves != 0 || recorded != "" || f.dials != 2 {
					t.Fatal("untrusted hint accepted or retried")
				}
				return
			}
			if err != nil || conn != f.connection {
				t.Fatal(err)
			}
			switch mode {
			case "preferred":
				if f.dials != 1 || f.discovers != 0 || f.saves != 1 || recorded != preferred {
					t.Fatal("did not prefer matching route")
				}
			case "wrong-port":
				if f.dials != 2 || f.discovers != 1 || recorded != preferred {
					t.Fatal("invalid hint used")
				}
			case "path-change":
				if recorded != "" {
					t.Fatal("recorded across network change")
				}
			case "primary":
				if recorded != "127.0.0.1:4242" {
					t.Fatal(recorded)
				}
			}
		})
	}
}

func TestProductDialWorkspaceRouteDeadline(t *testing.T) {
	f := newProductDialFixture()
	f.source.route = func() (string, func(string)) {
		return "127.0.0.2:4242", func(string) { f.now = f.start.Add(12 * time.Second) }
	}
	if conn, err := f.source.next(context.Background(), f.options); conn != nil || err == nil || f.connection.closes != 1 {
		t.Fatal("expired connection survived route recording")
	}
}
