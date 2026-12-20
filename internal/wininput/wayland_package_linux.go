package wininput

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/securefs"
	"golang.org/x/sys/unix"
)

const packageAgent = "/usr/lib/krasis/krasis-agent"
const captureEnv = "KRASIS_PAUSED_CAPTURE_V1"
const captureGrace = 20 * time.Second

type packageKey struct{}
type capturePeerKey struct{}
type capturePeer struct {
	fingerprint string
	automatic   bool
}

// Only the agent image changes. The same child keeps its own live portal
// connection, disabled. No portal handle or input event is serialized.
type pausedCapture struct {
	inputFile, outputFile        *os.File
	Parent, Child, Input, Output int
	Binding                      [32]byte
	Width, Height                int32
	Until                        time.Time
}
type packageCapture struct {
	report    func(bool, string)
	agentPath string
	mu        sync.Mutex
	paused    pausedCapture
	pointer   *WaylandPointer
	timer     *time.Timer
	incoming  bool
}

func CapturePeer(ctx context.Context, fingerprint string, automatic bool) context.Context {
	return context.WithValue(ctx, capturePeerKey{}, capturePeer{fingerprint, automatic})
}

func PackageCapture(ctx context.Context, report func(bool, string)) (context.Context, func(bool)) {
	raw := os.Getenv(captureEnv)
	os.Unsetenv(captureEnv)
	exe, err := os.Executable()
	if err != nil || exe != packageAgent || !IsWaylandSession() {
		return ctx, nil
	}
	c := &packageCapture{agentPath: packageAgent, report: report}
	if raw != "" {
		c.restore(raw)
	}
	return context.WithValue(ctx, packageKey{}, c), c.finish
}

func (c *packageCapture) note(outgoing bool, code string) {
	if c.report != nil {
		c.report(outgoing, code)
	}
}

func (p *WaylandPointer) PauseForPackage(ctx context.Context) bool {
	return p.packagePause != nil && p.packagePause(ctx)
}

func captureBinding(peer string, edge control.ScreenEdge, rearm int32, band control.EdgeSpan, slot control.ScreenEdge) [32]byte {
	return sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d/%d/%d/%s", peer, edge, rearm, band.Start, band.End, slot)))
}

func parkPackagePointer(ctx context.Context, p *WaylandPointer, pid int, in io.WriteCloser, out io.ReadCloser) bool {
	c, _ := ctx.Value(packageKey{}).(*packageCapture)
	peer, _ := ctx.Value(capturePeerKey{}).(capturePeer)
	input, iok := in.(*os.File)
	output, ook := out.(*os.File)
	if c == nil || !iok || !ook || len(peer.fingerprint) != 64 {
		return false
	}
	// Maintenance can restart the current image or replace it. The runner
	// only parks on clean maintenance cancellation. finishWithArgs requires
	// a confirmed upgrade stop and opens the trusted image before re-exec.
	installed, err := os.Stat(c.agentPath)
	if err != nil || !installed.Mode().IsRegular() {
		return false
	}
	if p.size.Count != 1 || p.HasAlternate() {
		c.note(true, "INELIGIBLE")
		return false
	}
	if !p.claim(captureParked) || p.pauseCapture() != nil || p.DisplayChanged() {
		c.note(true, "UNAVAILABLE")
		return false
	}
	state := pausedCapture{Parent: os.Getpid(), Child: pid, inputFile: input, outputFile: output, Width: p.size.Width, Height: p.size.Height,
		Binding: captureBinding(peer.fingerprint, p.edge, p.rearm, p.band, p.slot), Until: time.Now().Add(captureGrace)}
	return c.store(p, state, false)
}

func (c *packageCapture) store(p *WaylandPointer, s pausedCapture, incoming bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pointer != nil || !time.Now().Before(s.Until) {
		return false
	}
	c.pointer, c.paused, c.incoming = p, s, incoming
	c.timer = time.AfterFunc(time.Until(s.Until), func() {
		c.mu.Lock()
		expired := c.pointer == p && c.paused.Until == s.Until
		if expired {
			c.pointer = nil
		}
		c.mu.Unlock()
		if expired {
			p.Close()
			c.note(!incoming, "EXPIRED")
		}
	})
	return true
}

func (c *packageCapture) finish(upgrade bool) {
	c.finishWithArgs(upgrade, []string{c.agentPath})
}

func (c *packageCapture) finishWithArgs(upgrade bool, args []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.pointer
	if p == nil {
		return
	}
	c.timer.Stop()
	c.pointer = nil
	defer p.Close()
	if !upgrade || c.incoming || !time.Now().Before(c.paused.Until) {
		return
	}
	image, err := securefs.OpenTrustedExecutable(filepath.Dir(c.agentPath), "krasis-agent")
	if err != nil {
		return
	}
	defer image.Close()
	_ = execCapture(image, args, c.paused)
}

// Pin each open pipe while duplicating it. A dying helper can close the
// originals concurrently, and the runtime can reuse their descriptor numbers.
func duplicatePipe(file *os.File) (int, error) {
	raw, err := file.SyscallConn()
	if err != nil {
		return -1, err
	}
	var fd int
	var dupErr error
	if err := raw.Control(func(n uintptr) {
		fd, dupErr = unix.FcntlInt(n, unix.F_DUPFD_CLOEXEC, 3)
	}); err != nil {
		return -1, err
	}
	return fd, dupErr
}

func execCapture(image *os.File, args []string, s pausedCapture) error {
	var err error
	s.Input, err = duplicatePipe(s.inputFile)
	if err != nil {
		return err
	}
	defer unix.Close(s.Input)
	s.Output, err = duplicatePipe(s.outputFile)
	if err != nil {
		return err
	}
	defer unix.Close(s.Output)
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	// Avoid leaking pipe ends to a concurrent fork during the exec window.
	syscall.ForkLock.Lock()
	defer syscall.ForkLock.Unlock()
	for _, fd := range []int{s.Input, s.Output} {
		if _, err := unix.FcntlInt(uintptr(fd), unix.F_SETFD, 0); err != nil {
			return err
		}
		defer unix.CloseOnExec(fd)
	}
	return syscall.Exec(fmt.Sprintf("/proc/self/fd/%d", image.Fd()), args, append(os.Environ(), captureEnv+"="+string(data)))
}

func (c *packageCapture) restore(raw string) {
	var s pausedCapture
	if json.Unmarshal([]byte(raw), &s) != nil || s.Parent != os.Getpid() || s.Child <= 1 || s.Input < 3 || s.Output < 3 || s.Input == s.Output {
		return
	}
	// The helper may have exited between duplication and exec. Retire
	// inherited pipe ends even when its procfs entries have disappeared.
	adopted := false
	for _, fd := range []int{s.Input, s.Output} {
		var st unix.Stat_t
		if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFIFO {
			return
		}
		unix.CloseOnExec(fd)
		defer func() {
			if !adopted {
				_ = unix.Close(fd)
			}
		}()
	}
	proc := fmt.Sprintf("/proc/%d", s.Child)
	status, err := os.ReadFile(proc + "/status")
	if err != nil || !strings.Contains(string(status), fmt.Sprintf("\nPPid:\t%d\n", s.Parent)) {
		return
	}
	for stream, fd := range []int{s.Input, s.Output} {
		a, e := os.Stat(fmt.Sprintf("/proc/self/fd/%d", fd))
		b, f := os.Stat(fmt.Sprintf("%s/fd/%d", proc, stream))
		if e != nil || f != nil || a.Mode()&os.ModeNamedPipe == 0 || !os.SameFile(a, b) {
			return
		}
	}
	child, err := os.FindProcess(s.Child)
	if err != nil {
		return
	}
	adopted = true
	in, out := os.NewFile(uintptr(s.Input), "capture-input"), os.NewFile(uintptr(s.Output), "capture-output")
	root, stop := context.WithCancel(context.Background())
	p := &WaylandPointer{input: in, events: make(chan pointerMessage), done: make(chan struct{}), size: DisplayGeometry{Count: 1, Width: s.Width, Height: s.Height}}
	p.phase.Store(captureParked)
	p.stop = func() { stop(); _ = child.Kill() }
	p.watchHelper(root, in, out, func() error { _, err := child.Wait(); return err }, s.Child)
	if !p.size.Valid() || time.Until(s.Until) > captureGrace || !c.store(p, s, true) {
		p.Close()
	}
}

func resumePackagePointer(ctx context.Context, image *os.File, edge control.ScreenEdge, rearm int32, band control.EdgeSpan, alternate WaylandAlternate, slot control.ScreenEdge) *WaylandPointer {
	c, _ := ctx.Value(packageKey{}).(*packageCapture)
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.pointer
	if p == nil {
		return nil
	}
	c.timer.Stop()
	c.pointer = nil
	s := c.paused
	peer, _ := ctx.Value(capturePeerKey{}).(capturePeer)
	reason := ""
	switch {
	case !c.incoming || !peer.automatic || ctx.Err() != nil:
		reason = "INELIGIBLE"
	case !time.Now().Before(s.Until):
		reason = "EXPIRED"
	case alternate != (WaylandAlternate{}) || s.Binding != captureBinding(peer.fingerprint, edge, rearm, band, slot):
		reason = "CHANGED"
	case !sameCaptureImage(s.Child, image):
		reason = "HELPER"
	case p.pauseCapture() != nil || p.DisplayChanged():
		reason = "UNAVAILABLE"
	// Validation and the pause fence can consume the last of the grace period.
	case !time.Now().Before(s.Until):
		reason = "EXPIRED"
	case ctx.Err() != nil || !p.phase.CompareAndSwap(captureParked, capturePaused):
		reason = "UNAVAILABLE"
	}
	if reason != "" {
		c.note(!c.incoming, reason)
		p.Close()
		return nil
	}
	c.note(false, "REUSED")
	p.edge, p.rearm, p.band, p.slot = edge, rearm, band, slot
	return p
}

// A changed native helper must be restarted and obtain its own permission.
func sameCaptureImage(pid int, image *os.File) bool {
	live, err := os.Open(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return false
	}
	defer live.Close()
	a, b := sha256.New(), sha256.New()
	if _, err = io.Copy(a, live); err != nil {
		return false
	}
	if _, err = io.Copy(b, io.NewSectionReader(image, 0, 1<<63-1)); err != nil {
		return false
	}
	return string(a.Sum(nil)) == string(b.Sum(nil))
}
