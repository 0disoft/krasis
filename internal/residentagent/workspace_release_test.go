//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/transport"
)

func TestMotionHeldButton(t *testing.T) { testPaths(t, "session-v4", "held-button") }

func TestMotionStalledRelease(t *testing.T) { testPaths(t, "session-v4", "stalled") }

func TestMotionStalledFault(t *testing.T) { testPaths(t, "session-v4", "stalled-fault") }

type motionStall struct {
	freeze              atomic.Bool
	rejectNew           atomic.Bool
	cut                 chan struct{}
	blocked, thaw, done chan struct{}
}

// Relay encrypted bytes unchanged. Only the first socket (motion) from the
// listener to the dialer is held; neither primary nor release traffic stops.
func stallMotion(t *testing.T, ctx context.Context, p *previewPair) *motionStall {
	gate := &motionStall{cut: make(chan struct{}), blocked: make(chan struct{}), thaw: make(chan struct{}), done: make(chan struct{})}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	target := (&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(p.requests[0].MotionPort)}).String()
	p.requests[1].MotionPort = uint16(ln.Addr().(*net.TCPAddr).Port)
	context.AfterFunc(ctx, func() { ln.Close() })
	go func() {
		defer ln.Close()
		for i := range 5 {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			server, err := cutoverSocket(ctx, target, false)
			if err != nil {
				client.Close()
				return
			}
			closeBoth := func() { client.Close(); server.Close() }
			if i == 2 && gate.rejectNew.Load() {
				closeBoth()
				continue
			}
			context.AfterFunc(ctx, closeBoth)
			go func() { io.Copy(server, client); server.Close() }()
			go func() {
				defer closeBoth()
				if i != 0 {
					io.Copy(client, server)
					return
				}
				defer close(gate.done)
				buf := make([]byte, 32768)
				for {
					n, e := server.Read(buf)
					if n > 0 {
						if gate.freeze.Swap(false) {
							close(gate.blocked)
							select {
							case <-gate.thaw:
							case <-gate.cut:
								closeBoth()
								return
							case <-ctx.Done():
								return
							}
						}
						if _, err := client.Write(buf[:n]); err != nil {
							return
						}
					}
					if e != nil {
						return
					}
				}
			}()
		}
	}()
	return gate
}

func (g *motionStall) check(t *testing.T, ctx context.Context, p *previewPair, h [2]previewHook, d [2]*previewDesktop, floor uint64) {
	g.hold(t, ctx, h, d)
	if !h[0].session.Offer(control.InputAction{Kind: control.InputButtonDown, Code: 1}) {
		t.Fatal("queued press refused")
	}
	// Only one side requests a stop. The other must release its key without
	// waiting for the frozen bytes or the normal motion read deadline.
	deadline, cancel := context.WithTimeout(ctx, transport.FrameWriteTimeout*3/4)
	defer cancel()
	done := make(chan string, 1)
	go func() { res, _ := p.nodes[0].operations.Disconnect(ctx, localapi.OperationRequest{}); done <- res.Code }()
	if got := previewRead(t, deadline, d[1].events); got != "-30" {
		t.Fatal("unexpected input", got)
	}
	if got := previewRead(t, deadline, done); got != "disconnected" {
		t.Fatal(got)
	}
	for _, n := range p.nodes {
		n.operations.mu.Lock()
		end := n.operations.sessionDone
		n.operations.mu.Unlock()
		if end != nil {
			previewRead(t, deadline, end)
		}
		if s := pairState(t, n); s.Outstanding || s.Floor != floor {
			t.Fatal("release not confirmed", s.Outstanding, s.Floor)
		}
	}
	close(g.thaw)
	previewRead(t, ctx, g.done)
	for _, dev := range d {
		if len(dev.events) != 0 || len(dev.hooks) != 0 {
			t.Fatal("late input or new owner")
		}
	}
}

func TestReleaseLaneFence(t *testing.T) {
	for _, fault := range []string{"ok", "stale", "duplicate", "missing", "local-unverified"} {
		t.Run(fault, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			p := newPreviewPair(t, ctx)
			p.review(t, ctx, "activate")
			p.both(t, ctx, "activated")
			node := p.nodes[0]
			j, err := appsettings.OpenPairJournal(node.operations.localAppData)
			if err != nil {
				t.Fatal(err)
			}
			term := j.State().Floor + 1
			if err = j.Reserve(term, false); err != nil {
				t.Fatal(err)
			}
			a, b := net.Pipe()
			defer a.Close()
			defer b.Close()
			lane := func(c net.Conn) *releaseLane {
				if err := c.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
					t.Fatal(err)
				}
				reader, err := transport.NewReader(c)
				if err != nil {
					t.Fatal(err)
				}
				writer, err := transport.NewWriter(c)
				if err != nil {
					t.Fatal(err)
				}
				return &releaseLane{raw: c, reader: reader, writer: writer, generation: transport.InputV4Result{Binding: [16]byte{1}, Entry: term, Path: 1}}
			}
			source := nativePairSource{journal: j, term: term, releaseLane: lane(a)}
			other := lane(b)
			finish := make(chan struct{})
			done := make(chan error, 1)
			run := source.wrap(func(ctx context.Context, c agent.Config, d agent.Dependencies) (agent.Result, error) {
				<-ctx.Done()
				c.TerminationObserver(agent.SessionTermination{Trigger: true})
				select {
				case <-finish:
				case <-t.Context().Done():
					return agent.Result{}, agent.ErrRecoveryUnverified
				}
				proof := agent.RecoveryReport{ForwardingStopped: agent.RecoveryConfirmed, WorkersJoined: agent.RecoveryConfirmed, NativeOwnersReleased: agent.RecoveryConfirmed, PressedLedgerEmpty: agent.RecoveryConfirmed}
				if fault == "local-unverified" {
					proof.PressedLedgerEmpty = agent.RecoveryUnknown
				}
				return agent.Result{FinalState: control.StateLocal, Recovery: proof}, context.Cause(ctx)
			})
			go func() { _, e := run(ctx, agent.Config{}, agent.Dependencies{}); done <- e }()
			if err := other.send(transport.InputCancel, false); err != nil {
				t.Fatal(err)
			}
			if stop, err := other.receive(transport.InputCancel); err != nil || stop {
				t.Fatal(stop, err)
			}
			close(finish)
			_, err = other.receive(transport.InputReleased)
			if fault == "local-unverified" {
				if !errors.Is(err, io.EOF) {
					t.Fatal("unexpected release", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				select {
				case <-done:
					t.Fatal("returned before peer release")
				default:
				}
				kind := transport.InputReleased
				switch fault {
				case "stale":
					other.generation.Entry++
				case "duplicate":
					kind = transport.InputCancel
				case "missing":
					b.Close()
				}
				if fault != "missing" {
					if err := other.send(kind, false); err != nil {
						t.Fatal(err)
					}
				}
			}
			err = previewRead(t, ctx, done)
			if !errors.Is(err, errGenerationCanceled) || errors.Is(err, agent.ErrRecoveryUnverified) != (fault != "ok") {
				t.Fatal(err)
			}
			if s := pairState(t, node); s.Outstanding != (fault != "ok") {
				t.Fatal("incorrect generation fence", s.Outstanding)
			}
		})
	}
}

func (g *motionStall) hold(t *testing.T, ctx context.Context, h [2]previewHook, d [2]*previewDesktop) {
	h[0].cross(t, ctx, 0)
	previewRead(t, ctx, d[1].armed)
	if !h[0].session.Offer(control.InputAction{Kind: control.InputKeyDown, Code: 30}) || previewRead(t, ctx, d[1].events) != "+30" {
		t.Fatal("key not held")
	}
	g.freeze.Store(true)
	for range 12 {
		if !h[0].session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 3}) {
			t.Fatal("move refused")
		}
	}
	previewRead(t, ctx, g.blocked)

}

// Simulate the sending worker failing while an earlier movement is still in
// transit. Keep the old bytes until both replacement hooks have started.
func (g *motionStall) fail(t *testing.T, ctx context.Context, h *[2]previewHook, d [2]*previewDesktop) {
	g.hold(t, ctx, *h, d)
	deadline, cancel := context.WithTimeout(ctx, transport.FrameWriteTimeout*3/4)
	defer cancel()
	h[0].session.Abort(errors.New("source failure"))
	if got := previewRead(t, deadline, d[1].events); got != "-30" {
		t.Fatal("unexpected input", got)
	}
	for i, dev := range d {
		h[i] = previewRead(t, ctx, dev.hooks)
	}
	close(g.thaw)
	previewRead(t, ctx, g.done)
}

// The reviewed alternate IP remains identical on both ends. Only the port
// is translated so the test can disconnect this socket independently.
func relayAddress(t *testing.T, ctx context.Context, p *previewPair) func() {
	endpoint := func(i int) string {
		return (&net.TCPAddr{IP: net.IPv4(127, 0, 0, 2), Port: int(p.requests[i].MotionPort)}).String()
	}
	ln, err := net.Listen("tcp4", endpoint(1))
	if err != nil {
		t.Fatal(err)
	}
	target := endpoint(0)
	context.AfterFunc(ctx, func() { ln.Close() })
	cut := make(chan func(), 1)
	go func() {
		defer ln.Close()
		client, e := ln.Accept()
		if e != nil {
			return
		}
		defer client.Close()
		server, e := cutoverSocket(ctx, target, false)
		if e != nil {
			return
		}
		defer server.Close()
		closeBoth := func() { client.Close(); server.Close() }
		context.AfterFunc(ctx, closeBoth)
		cut <- closeBoth
		go io.Copy(server, client)
		io.Copy(client, server)
	}()
	return func() { previewRead(t, ctx, cut)() }
}
