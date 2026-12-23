package agent

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/transport"
)

// The supervisor and its dial source survive the remote process. Only the
// session workload is replaced with a blocking read to isolate transport loss.
func TestRecoveryTargetProcessRestart(t *testing.T) {
	exerciseListenerRestart(t, 1)
}

// With no network notification, let the authenticated peer return at the
// start of a backoff that would normally have grown to two seconds.
func TestRecentRecoveryAfterRefusals(t *testing.T) {
	exerciseListenerRestart(t, 5)
}

func exerciseListenerRestart(t *testing.T, restartAt int) {
	dir := filepath.Join(t.TempDir(), "identity")
	if _, err := peercredentials.Generate(dir, "127.0.0.1", time.Now()); err != nil {
		t.Fatal(err)
	}
	client, err := transport.NewClientTLSConfig(loadAgentIdentity(t, filepath.Join(dir, "connector")), loadAgentRoots(t, filepath.Join(dir, "connector", "ca.pem")), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	addr := "127.0.0.1:0"
	launch := func() *exec.Cmd {
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestRecoveryListenerHelper$")
		cmd.Env = append(os.Environ(), "KRASIS_TEST_LISTENER_DIR="+dir, "KRASIS_TEST_LISTENER_ADDR="+addr)
		cmd.Stderr = os.Stderr
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}
		})
		reader := bufio.NewScanner(out)
		if !reader.Scan() {
			t.Fatal("listener did not start", reader.Err())
		}
		bound := reader.Text()
		tcp, err := net.ResolveTCPAddr("tcp4", bound)
		if err != nil || !tcp.IP.IsLoopback() || addr != "127.0.0.1:0" && bound != addr {
			t.Fatal("unexpected listener", bound)
		}
		addr = bound
		return cmd
	}
	child := launch()
	dial, err := NewDialSource(addr, client, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	sessions, waits := 0, 0
	var ready time.Time
	err = RunSupervisor(ctx, SupervisorConfig{
		Session: Config{QueueCapacity: 1, Now: time.Now}, Backoff: DefaultBackoffPolicy(), Now: time.Now,
		RecentRetry: func(time.Time) time.Duration { return 750 * time.Millisecond },
		Wait: func(ctx context.Context, d time.Duration) error {
			waits++
			if sessions == 1 && waits == restartAt && ready.IsZero() {
				child = launch()
				ready = time.Now()
			}
			return Wait(ctx, d)
		},
	}, SupervisorDependencies{Source: dial, Hook: &idleHook{}, Input: newTestInput(false), Effects: noopEffects{}, Authorizer: acceptingAuthorizer{},
		RunSession: func(_ context.Context, _ Config, deps Dependencies) (Result, error) {
			sessions++
			local := Result{FinalState: control.StateLocal}
			if sessions == 1 {
				if err := child.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				if err := child.Wait(); err == nil {
					t.Fatal("peer was not killed")
				}
				if _, err := deps.Connection.ReadFrame(); err != nil {
					return local, err
				}
				t.Fatal("expected link loss")
			}
			elapsed := time.Since(ready)
			if ready.IsZero() || elapsed > 2*time.Second {
				t.Fatal("restart exceeded budget", elapsed)
			}
			t.Logf("loopback listener restart to supervisor ACTIVE=%s elapsed_us=%d", elapsed, elapsed.Microseconds())
			cancel()
			return local, ctx.Err()
		}})
	if !errors.Is(err, context.Canceled) || sessions != 2 {
		t.Fatal(sessions, err)
	}
}

func TestRecoveryListenerHelper(t *testing.T) {
	root := os.Getenv("KRASIS_TEST_LISTENER_DIR")
	if root == "" {
		t.Skip("subprocess only")
	}
	addr, err := net.ResolveTCPAddr("tcp4", os.Getenv("KRASIS_TEST_LISTENER_ADDR"))
	if err != nil || !addr.IP.IsLoopback() {
		t.Fatal("loopback required")
	}
	server, err := transport.NewServerTLSConfig(loadAgentIdentity(t, filepath.Join(root, "listener")), loadAgentRoots(t, filepath.Join(root, "listener", "ca.pem")))
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.ListenTCP("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	fmt.Println(l.Addr())
	raw, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	c, err := transport.NewPeerConnection(t.Context(), tls.Server(raw, server))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.ReadFrame()
}
