package residentagent

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/truststore"
)

type invitationCloser struct{}

func (invitationCloser) Close() error { return nil }

type pinTestListener struct {
	net.Listener
	first net.Conn
}

func (l *pinTestListener) Accept() (net.Conn, error) {
	if l.first != nil {
		conn := l.first
		l.first = nil
		return conn, nil
	}
	return l.Listener.Accept()
}

func TestPINRegistrationOverAuthenticatedLocalAPI(t *testing.T) {
	for _, test := range []struct {
		name              string
		wrongPIN          bool
		missingClientCert bool
	}{
		{name: "matching"},
		{name: "wrong", wrongPIN: true},
		{name: "matching_after_tls_rejection", missingClientCert: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			a, b := newFlowNode(t, ctx), newFlowNode(t, ctx)
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			accept := &pinTestListener{Listener: listener}
			var rejectedClient net.Conn
			if test.missingClientCert {
				accept.first, rejectedClient = net.Pipe()
				defer accept.first.Close()
				defer rejectedClient.Close()
			}
			a.pairing.listen = func(string, string) (net.Listener, error) { return accept, nil }
			a.pairing.advertise = func(context.Context, string, int) (io.Closer, error) { return invitationCloser{}, nil }
			ca, err := localapi.OpenClient(a.control)
			if err != nil {
				t.Fatal(err)
			}
			cb, err := localapi.OpenClient(b.control)
			if err != nil {
				t.Fatal(err)
			}
			allow := true
			invite, err := ca.Pair(ctx, localapi.OperationRequest{PairingAction: "PIN_LISTEN", PeerAlias: "right", AllowInboundControl: &allow})
			if err != nil || invite.Code != "pin_waiting" || len(invite.Confirmation) != 6 {
				t.Fatalf("invitation: %s %v", invite.Code, err)
			}
			pin := invite.Confirmation
			manual, err := ca.Pair(ctx, localapi.OperationRequest{PairingAction: "CONFIRM", PairingID: invite.PairingID, ConfirmationCode: pin})
			if err != nil || manual.Code != "invalid_request" {
				t.Fatal("PIN invitation accepted a legacy confirmation")
			}
			if rejectedClient != nil {
				if err := rejectedClient.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
					t.Fatal(err)
				}
				client := tls.Client(rejectedClient, &tls.Config{
					MinVersion: tls.VersionTLS13, NextProtos: []string{"krasis-pin/1"},
					InsecureSkipVerify: true, // The in-memory fixture tests server-side client authentication.
				})
				var buf [1]byte
				if _, err := client.Read(buf[:]); err == nil || !strings.Contains(err.Error(), "certificate required") {
					t.Fatalf("expected TLS rejection for missing client certificate, got %v", err)
				}
				if _, err := rejectedClient.Read(buf[:]); !errors.Is(err, io.EOF) {
					t.Fatalf("rejected connection was not closed: %v", err)
				}
				status, err := ca.Pair(ctx, localapi.OperationRequest{PairingAction: "STATUS", PairingID: invite.PairingID})
				if err != nil || status.Code != "pin_waiting" || status.Confirmation != pin {
					t.Fatalf("invitation after TLS rejection: %s %v", status.Code, err)
				}
			}
			if test.wrongPIN {
				if pin == "000000" {
					pin = "111111"
				} else {
					pin = "000000"
				}
			}
			joined, err := cb.Pair(ctx, localapi.OperationRequest{PairingAction: "PIN_DIAL", PeerAlias: "left", AllowInboundControl: &allow, Address: listener.Addr().String(), PairingID: invite.PairingID, ConfirmationCode: pin})
			if err != nil || joined.Code != "pin_waiting" {
				t.Fatalf("join: %s %v", joined.Code, err)
			}
			for _, node := range []flowNode{a, b} {
				node.pairing.mu.Lock()
				job := node.pairing.job
				node.pairing.mu.Unlock()
				select {
				case <-job.done:
				case <-time.After(3 * time.Second):
					t.Fatal("PIN exchange stalled")
				}
				node.pairing.mu.Lock()
				code, secret := job.code, job.pin
				node.pairing.mu.Unlock()
				if secret != "" {
					t.Fatal("finished job retained PIN")
				}
				if test.wrongPIN {
					if code != "pairing_failed" {
						t.Fatal("wrong PIN did not fail")
					}
					if _, err := node.pairing.trust.List(); !errors.Is(err, truststore.ErrStoreNotFound) {
						t.Fatal("wrong PIN wrote trust")
					}
				} else {
					if code != "pairing_completed" {
						t.Fatalf("registration failed: %s", code)
					}
					profile, err := node.pairing.trust.Connection(job.alias)
					if err != nil || profile.Address != "127.0.0.1:45872" {
						t.Fatalf("connection profile: %v", err)
					}
					want := "LEFT"
					if node.pairing == a.pairing {
						want = "RIGHT"
					}
					if profile.Edge != want {
						t.Fatal("wrong screen edge")
					}
				}
			}
		})
	}
}
