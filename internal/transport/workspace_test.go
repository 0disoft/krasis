package transport

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestWorkspaceV1Channel(t *testing.T) {
	for _, proto := range []string{WorkspaceALPN, ALPNProtocol} {
		fixture := newTLSFixture(t)
		s := mustServerTLSConfig(t, fixture.serverIdentity, fixture.roots)
		c := mustClientTLSConfig(t, fixture.clientIdentity, fixture.roots, fixture.serverName)
		s.NextProtos = []string{proto}
		c.NextProtos = []string{proto}
		server, client := openTLSPair(t, s, c)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		done := make(chan error, 1)
		go func() { done <- client.HandshakeContext(ctx) }()
		rx, err := NewWorkspaceChannel(ctx, server)
		if e := <-done; e != nil {
			t.Fatal(e)
		}
		cancel()
		if proto != WorkspaceALPN {
			if !errors.Is(err, ErrPeerALPN) {
				t.Fatal(err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		tx, err := NewWorkspaceChannel(context.Background(), client)
		if err != nil {
			t.Fatal(err)
		}
		id := v1.SeedID("test", "a")
		b := v1.Binding{Source: id, Target: v1.SeedID("test", "b"), Workspace: id, Session: id, Lease: id, Route: id, Epoch: id, Grant: 1, Revision: 1, Term: 1}
		m := WorkspaceControl{4, "prepare", b}
		f, _ := m.Frame()
		if err := tx.Writer.WriteFrame(f); err != nil {
			t.Fatal(err)
		}
		read, err := rx.Reader.ReadFrame()
		if err != nil {
			t.Fatal(err)
		}
		if got, err := DecodeWorkspaceControl(read); err != nil || got != m {
			t.Fatal(err)
		}
		read.Payload = append(read.Payload, ' ')
		if _, err := DecodeWorkspaceControl(read); err == nil {
			t.Fatal("noncanonical")
		}
		input, _ := NewInputContext(b)
		a := control.InputAction{Kind: control.InputPointerMove, DeltaX: -77}
		f, err = input.Encode(1, a)
		if err != nil {
			t.Fatal(err)
		}
		if seq, got, err := input.Decode(f); seq != 1 || got != a || err != nil {
			t.Fatal(err)
		}
		b.Term++
		other, _ := NewInputContext(b)
		if _, _, err := other.Decode(f); err == nil {
			t.Fatal("wrong term")
		}
		var buf bytes.Buffer
		w, _ := NewWriter(&buf)
		r, _ := NewReader(&buf)
		r.version = 2
		if err = w.WriteFrame(f); err != nil {
			t.Fatal(err)
		}
		if _, err = r.ReadFrame(); !errors.Is(err, ErrFrameVersion) {
			t.Fatal(err)
		}
	}
}
