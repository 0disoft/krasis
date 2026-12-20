package wininput

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

// Replace the running test program, not the installed agent. The shell stands
// in for a compositor helper that never grants a second capture session.
func TestPackageCaptureReexec(t *testing.T) {
	if os.Getenv("KRASIS_TEST_REEXEC") == "1" {
		testCaptureImage(t)
		return
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "krasis-agent")
	original, err := os.Open("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	next, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(next, original); err != nil {
		t.Fatal(err)
	}
	if err = next.Close(); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"resume", "restart", "cancelled", "peer", "layout", "manual", "image", "expired", "revoked"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			program := "/proc/self/exe"
			if mode == "restart" || mode == "cancelled" {
				// Start and re-exec the very same file, as on a maintenance restart.
				program = path
			}
			cmd := exec.CommandContext(ctx, program, "-test.run=^TestPackageCaptureReexec$")
			cmd.Env = append(os.Environ(), "KRASIS_TEST_REEXEC=1", "KRASIS_TEST_AGENT="+path, "KRASIS_TEST_MODE="+mode)
			cmd.WaitDelay = time.Second
			output, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(output), "verified "+mode) {
				t.Fatalf("replacement: %v %s", err, output)
			}
		})
	}
}

func testCaptureImage(t *testing.T) {
	mode := os.Getenv("KRASIS_TEST_MODE")
	c := &packageCapture{agentPath: os.Getenv("KRASIS_TEST_AGENT")}
	peer := strings.Repeat("a", 64)
	ctx := context.WithValue(t.Context(), packageKey{}, c)
	edge := control.ScreenEdgeRight
	if raw := os.Getenv(captureEnv); raw != "" {
		os.Unsetenv(captureEnv)
		var observed string
		c.report = func(outgoing bool, code string) {
			if outgoing {
				t.Error("replacement reported an outgoing event")
			}
			observed = code
		}
		c.restore(raw)
		defer c.finish(false)
		if c.pointer == nil {
			t.Fatal("missing paused helper")
		}
		p := c.pointer
		if mode == "peer" {
			peer = strings.Repeat("b", 64)
		}
		if mode == "layout" {
			edge = control.ScreenEdgeLeft
		}
		if mode == "expired" {
			c.paused.Until = time.Now().Add(-time.Second)
		}
		if mode == "revoked" {
			p.stop()
			<-p.Done()
		}
		imagePath := "/bin/sh"
		if mode == "image" {
			imagePath = "/proc/self/exe"
		}
		image, err := os.Open(imagePath)
		if err != nil {
			t.Fatal(err)
		}
		defer image.Close()
		got := resumePackagePointer(CapturePeer(ctx, peer, mode != "manual"), image, edge, 32, control.EdgeSpan{}, WaylandAlternate{}, "")
		want := map[string]string{"resume": "REUSED", "restart": "REUSED", "peer": "CHANGED", "layout": "CHANGED", "manual": "INELIGIBLE", "image": "HELPER", "expired": "EXPIRED", "revoked": "HELPER"}
		if observed != want[mode] {
			t.Fatalf("capture report: got %s, want %s", observed, want[mode])
		}
		if mode == "resume" || mode == "restart" {
			if got != p || got.Geometry().Width != 1920 {
				t.Fatal("capture lost")
			}
			run, cancel := context.WithCancel(t.Context())
			defer cancel()
			ready := false
			got.RunWithBoundary(run, nil, nil, func() { ready = true; cancel() })
			if !ready {
				t.Fatal("same helper did not rearm")
			}
			got.Close()
		} else {
			if got != nil {
				t.Fatal("unexpected reuse")
			}
			select {
			case <-p.Done():
			case <-time.After(time.Second):
				t.Fatal("old helper still running")
			}
		}
		fmt.Println("verified", mode)
		return
	}
	root, stop := context.WithCancel(context.Background())
	defer stop()
	cmd := exec.CommandContext(root, "/bin/sh", "-c", `while read -r command; do
  case "$command" in
   pause) echo 'paused 0 0';;
   enable) echo 'enabled 0 0';;
   *) exit 1;;
  esac
 done`)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &WaylandPointer{edge: edge, rearm: 32, size: DisplayGeometry{Count: 1, Width: 1920, Height: 1080}, input: in, stop: stop, events: make(chan pointerMessage), done: make(chan struct{})}
	p.watchHelper(root, in, out, cmd.Wait, cmd.Process.Pid)
	if !p.PauseForPackage(CapturePeer(ctx, peer, false)) {
		t.Fatal("pause failed")
	}
	if mode == "cancelled" {
		c.finish(false)
		select {
		case <-p.Done():
			fmt.Println("verified", mode)
		case <-time.After(time.Second):
			t.Fatal("cancelled restart retained capture")
		}
		return
	}
	c.finishWithArgs(true, []string{c.agentPath, "-test.run=^TestPackageCaptureReexec$"})
	t.Fatal("exec failed")
}
