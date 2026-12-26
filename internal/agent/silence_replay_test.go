package agent

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/transport"
)

type checkingPipe struct{ *framedConnection }

func (checkingPipe) SupportsLinkCheck() bool { return true }

// The remote reader drains the wire while its sender is stalled for 2.05s.
// The next lease must use the same stream and the previous key must be up.
func TestSilentSenderSameStream(t *testing.T) {
	for _, mode := range []string{"recover", "silent", "wrong", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				local, remote := openConnectionPair(t)
				ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
				input := &retirementLeaseInput{testInput: newTestInput(false)}
				cfg := DefaultConfig(control.BoundaryConfig{Edge: control.ScreenEdgeRight, ScreenWidth: 100, RearmDistance: 10})
				cfg.Liveness = &LivenessPolicy{HeartbeatInterval: 250 * time.Millisecond, PeerTimeout: 2 * time.Second}
				var conn Connection = checkingPipe{local}
				if mode == "legacy" {
					conn = local
				}
				done := make(chan error, 1)
				go func() {
					defer close(done)
					_, err := RunSession(ctx, cfg, Dependencies{Connection: conn, Hook: &idleHook{}, Input: input, Effects: noopEffects{}, Authorizer: input})
					done <- err
				}()
				defer func() { cancel(); remote.Close(); <-done }()
				start, request, send := holdRemoteKey(t, ctx, remote)
				revoked := false
				var probe transport.Frame
				for {
					f, err := remote.ReadFrame()
					if err != nil {
						break
					}
					if f.Kind == transport.MessageControl {
						c, err := transport.DecodeControlPayload(f.Payload)
						if err != nil || c.Kind != transport.ControlLeaseRevoke || c.SessionID != "first" {
							t.Fatal(c, err)
						}
						revoked = true
					} else if f.Kind == transport.MessageHeartbeat && len(f.Payload) == 20 && f.Payload[2] == 1 {
						probe = f
						break
					}
				}
				synctest.Wait()
				input.ownerMu.Lock()
				released := !input.held && input.releases == 1 && !input.prematureClose
				input.ownerMu.Unlock()
				if !released {
					t.Fatal("key was not released before link check or disconnect")
				}
				if mode == "legacy" {
					if revoked || !errors.Is(<-done, peer.ErrPeerLivenessExpired) {
						t.Fatal("legacy expiry changed")
					}
					return
				}
				if !revoked || probe.Payload == nil || time.Since(start) >= 2*time.Second {
					t.Fatal("stream lost before confirmation", time.Since(start))
				}
				if mode != "silent" {
					time.Sleep(2050*time.Millisecond - time.Since(start))
					probe.Payload[2] = 2
					if mode == "wrong" {
						probe.Payload[4] ^= 1
					}
					send(probe)
				}
				if mode == "recover" {
					grant := request("second")
					grant.Kind = transport.ControlLeaseCommit
					payload, err := transport.EncodeControlPayload(grant)
					if err != nil {
						t.Fatal(err)
					}
					send(transport.Frame{Kind: transport.MessageControl, Payload: payload})
					// A grant alone does not prove that the new stream accepts input.
					for i, kind := range []control.InputActionKind{control.InputKeyDown, control.InputKeyUp} {
						envelope := control.InputEnvelope{SessionID: "second", Epoch: "epoch", Sequence: uint64(i + 1)}
						data, err := transport.EncodeInputPayload(envelope, control.InputAction{Kind: kind, Code: 65})
						if err != nil {
							t.Fatal(err)
						}
						send(transport.Frame{Kind: transport.MessageInput, Payload: data})
						synctest.Wait()
						input.ownerMu.Lock()
						owner, held, releases := input.owner, input.held, input.releases
						closes, premature := input.closes, input.prematureClose
						input.ownerMu.Unlock()
						if owner.SessionID != "second" || owner.Epoch != "epoch" || held != (i == 0) || releases != i+1 || closes != 1 || premature {
							t.Fatalf("%s after recovery: owner=%+v held=%v releases=%d closes=%d premature=%v", kind, owner, held, releases, closes, premature)
						}
					}
					return
				}
				err := <-done
				if err == nil || time.Since(start) > 2250*time.Millisecond {
					t.Fatal("failed check kept transport", err, time.Since(start))
				}
				if mode == "silent" && !errors.Is(err, peer.ErrPeerLivenessExpired) {
					t.Fatal(err)
				}
			})
		})
	}
}

func holdRemoteKey(t *testing.T, ctx context.Context, remote *framedConnection) (time.Time, func(string) transport.ControlCommand, func(transport.Frame)) {
	t.Helper()
	send := func(f transport.Frame) {
		t.Helper()
		if err := remote.WriteFrameContext(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	command := func(c transport.ControlCommand) {
		t.Helper()
		p, err := transport.EncodeControlPayload(c)
		if err != nil {
			t.Fatal(err)
		}
		send(transport.Frame{Kind: transport.MessageControl, Payload: p})
	}
	request := func(id string) transport.ControlCommand {
		t.Helper()
		command(transport.ControlCommand{Kind: transport.ControlLeaseRequest, SessionID: id, Epoch: "epoch", Edge: control.ScreenEdgeRight})
		f, err := remote.ReadFrame()
		if err != nil {
			t.Fatal(err)
		}
		grant, err := transport.DecodeControlPayload(f.Payload)
		if err != nil || grant.Kind != transport.ControlLeaseGrant || grant.SessionID != id {
			t.Fatal(grant, err)
		}
		return grant
	}
	grant := request("first")
	grant.Kind = transport.ControlLeaseCommit
	command(grant)
	start := time.Now()
	p, err := transport.EncodeInputPayload(control.InputEnvelope{SessionID: "first", Epoch: "epoch", Sequence: 1}, control.InputAction{Kind: control.InputKeyDown, Code: 65})
	if err != nil {
		t.Fatal(err)
	}
	send(transport.Frame{Kind: transport.MessageInput, Payload: p})

	return start, request, send
}

type signaledPress struct {
	*retirementLeaseInput
	pressed chan struct{}
}

func (i *signaledPress) Press(ctx context.Context, k control.PressedToken) error {
	if err := i.retirementLeaseInput.Press(ctx, k); err != nil {
		return err
	}
	close(i.pressed)
	return nil
}

// Exercise an actual TCP reset while a key is held, without native input.
func TestTCPResetDuringHeldKey(t *testing.T) {
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if err := l.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	client, err := net.DialTCP("tcp4", nil, l.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server, err := l.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	wrap := func(c *net.TCPConn) *framedConnection {
		if err := c.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		r, err := transport.NewReader(c)
		if err != nil {
			t.Fatal(err)
		}
		w, err := transport.NewWriter(c)
		if err != nil {
			t.Fatal(err)
		}
		return &framedConnection{Conn: c, reader: r, writer: w}
	}
	local, remote := wrap(server), wrap(client)
	input := &signaledPress{&retirementLeaseInput{testInput: newTestInput(false)}, make(chan struct{})}
	cfg := DefaultConfig(control.BoundaryConfig{Edge: control.ScreenEdgeRight, ScreenWidth: 100, RearmDistance: 10})
	cfg.Liveness = &LivenessPolicy{HeartbeatInterval: 250 * time.Millisecond, PeerTimeout: 2 * time.Second}
	done := make(chan error, 1)
	go func() {
		defer close(done)
		_, err := RunSession(ctx, cfg, Dependencies{Connection: checkingPipe{local}, Hook: &idleHook{}, Input: input, Effects: noopEffects{}, Authorizer: input})
		done <- err
	}()
	defer func() { cancel(); client.Close(); <-done }()
	holdRemoteKey(t, ctx, remote)
	select {
	case <-input.pressed:
	case <-ctx.Done():
		t.Fatal("missing key-down")
	}
	if err := client.SetLinger(0); err != nil {
		t.Fatal(err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil || ctx.Err() != nil {
			t.Fatal("reset did not end session", err)
		}
	case <-ctx.Done():
		t.Fatal("reset cleanup timed out")
	}
	input.ownerMu.Lock()
	defer input.ownerMu.Unlock()
	if input.held || input.releases != 1 || input.prematureClose {
		t.Fatal("key not released exactly once on reset")
	}
}
