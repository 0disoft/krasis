//go:build linux

package wininput

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/securefs"
	"github.com/0disoft/krasis/internal/syncgate"
)

// WaylandReceiver owns the compositor-approved virtual devices. The portal
// destroys them on child exit, including after an unexpected resident exit.
// The cursor model is private to one authenticated inbound lease.
type WaylandReceiver struct {
	*InputAdapter
	root     context.Context
	stop     context.CancelFunc
	done     chan struct{}
	messages chan pointerMessage
	input    io.WriteCloser
	// One command and one ACK at a time under gate.
	commandBuffer   [40]byte
	ackTimer        *time.Timer
	geometry        DisplayGeometry
	gate            syncgate.Mutex
	pending, active bool
	intent          control.ReturnIntent
	x, y            int32
}

func OpenWaylandReceiver(ctx context.Context, geometry DisplayGeometry, rearm int32, permission func(bool)) (*WaylandReceiver, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	image, err := securefs.OpenTrustedExecutable(filepath.Dir(exe), "krasis-wayland-inject")
	if err != nil {
		return nil, err
	}
	defer image.Close()
	root, stop := context.WithCancel(context.WithoutCancel(ctx))
	var args []string
	if geometry.Count == 2 {
		if !DualMonitorPreview || !geometry.Valid() {
			stop()
			return nil, ErrDisplayGeometryChanged
		}
		selected, other := geometry.MonitorRect(), geometry.Monitors[0]
		if selected == other {
			other = geometry.Monitors[1]
		}
		args = append(args, "--dual-monitor")
		for _, monitor := range []control.MonitorRect{selected, other} {
			for _, value := range [...]int32{monitor.Left, monitor.Top, monitor.Width, monitor.Height} {
				args = append(args, strconv.FormatInt(int64(value), 10))
			}
		}
	}
	cmd := exec.CommandContext(root, "/proc/self/fd/3", args...)
	cmd.Args[0] = image.Name()
	cmd.ExtraFiles = []*os.File{image}
	cmd.Stderr = os.Stderr
	r := &WaylandReceiver{root: root, stop: stop, done: make(chan struct{}), messages: make(chan pointerMessage, 1), geometry: geometry}
	r.InputAdapter, err = NewInputAdapterWithInjection(rearm, geometry.Width, (*waylandDevice)(r))
	if err != nil {
		stop()
		return nil, err
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		stop()
		return nil, err
	}
	r.input = in
	out, err := cmd.StdoutPipe()
	if err != nil {
		stop()
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		stop()
		in.Close()
		out.Close()
		return nil, err
	}
	go func() {
		defer close(r.done)
		scanner := bufio.NewScanner(out)
	read:
		for scanner.Scan() {
			m, err := parseReceiverMessage(scanner.Bytes())
			if err != nil {
				stop()
				break
			}
			select {
			case r.messages <- m:
			case <-root.Done():
				break read
			}
		}
		_ = cmd.Wait()
	}()
	if err := r.awaitReady(ctx, permission); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

func parseReceiverMessage(line []byte) (pointerMessage, error) {
	if bytes.Equal(line, []byte("ok 0 0")) {
		return pointerMessage{kind: "ok"}, nil
	}
	return parsePointerMessage(string(line))
}

func (r *WaylandReceiver) awaitReady(ctx context.Context, permission func(bool)) error {
	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()
	return r.waitForWaylandReady(ctx, timer.C, permission)
}

func (r *WaylandReceiver) waitForWaylandReady(ctx context.Context, timeout <-chan time.Time, permission func(bool)) error {
	waiting := false
	report := func(pending bool) {
		if permission != nil && pending != waiting {
			permission(pending)
		}
		waiting = pending
	}
	defer report(false)
	for {
		select {
		case m := <-r.messages:
			switch m.kind {
			case "permission_pending":
				report(true)
			case "permission_finished":
				report(false)
			case "ready":
				if m.x != int64(r.geometry.Width) || m.y != int64(r.geometry.Height) {
					return ErrDisplayGeometryChanged
				}
				return nil
			default:
				return ErrInputInjection
			}
		case <-r.done:
			return errors.New("Wayland remote input unavailable or declined")
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout:
			if err := ctx.Err(); err != nil {
				return err
			}
			if waiting {
				return ErrWaylandPermissionExpired
			}
			return errors.New("Wayland remote input preparation timed out")
		}
	}
}

func (r *WaylandReceiver) Close()                { r.stop(); _ = r.input.Close(); <-r.done }
func (r *WaylandReceiver) Done() <-chan struct{} { return r.done }

// A compositor does not expose the current system cursor to a Wayland client.
// Stage entry coordinates without moving it, so abort requires no pointer warp.
func (r *WaylandReceiver) PrepareEntry(ctx context.Context, edge control.ScreenEdge) error {
	if err := r.gate.LockContext(ctx); err != nil {
		return err
	}
	defer r.gate.Unlock()
	if r.pending || r.active {
		return ErrCursorEntryState
	}
	select {
	case <-r.done:
		return ErrInputInjection
	default:
	}
	x, y, err := cursorEntryPoint(edge, 0, 0, r.geometry.Width, r.geometry.Height, control.EdgeHeightFromContext(ctx))
	if err != nil {
		return err
	}
	r.x, r.y, r.pending = x, y, true
	r.setReturnGeometry(0, r.geometry.Height)
	return nil
}

func (r *WaylandReceiver) CommitEntry() {
	ctx, cancel := context.WithTimeout(r.root, 500*time.Millisecond)
	defer cancel()
	if err := r.gate.LockContext(ctx); err != nil {
		r.stop()
		return
	}
	defer r.gate.Unlock()
	if !r.pending || r.send(ctx, "move", r.x, r.y) != nil {
		r.stop()
		return
	}
	r.pending, r.active = false, true
}

func (r *WaylandReceiver) RollbackEntry(ctx context.Context) (application.CursorRollbackOutcome, error) {
	if err := r.gate.LockContext(ctx); err != nil {
		return "", err
	}
	defer r.gate.Unlock()
	r.pending = false
	return application.CursorRollbackNotRestored, nil
}

func (r *WaylandReceiver) ArmReturn(intent control.ReturnIntent, edge control.ScreenEdge) error {
	if err := r.gate.LockContext(r.root); err != nil {
		return err
	}
	defer r.gate.Unlock()
	if r.pending || r.active {
		return ErrCursorEntryState
	}
	if err := r.InputAdapter.ArmReturn(intent, edge); err != nil {
		return err
	}
	r.intent = intent
	return nil
}

func (r *WaylandReceiver) DisarmReturn(intent control.ReturnIntent) {
	// The control runtime serializes disarm after pressed input retirement.
	if err := r.gate.LockContext(r.root); err == nil {
		defer r.gate.Unlock()
		if r.intent.SessionID == intent.SessionID && r.intent.Epoch == intent.Epoch {
			r.pending, r.active = false, false
			r.intent = control.ReturnIntent{}
			r.InputAdapter.DisarmReturn(intent)
		}
	}
}

// RunSession has already drained the old lease and released pressed input.
// Return the cursor model to idle before accepting a new transport attempt.
func (r *WaylandReceiver) ResetAfterSession() error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.root), 500*time.Millisecond)
	defer cancel()
	if err := r.gate.LockContext(ctx); err != nil {
		return err
	}
	defer r.gate.Unlock()
	r.InputAdapter.DisarmReturn(r.intent)
	r.pending, r.active = false, false
	r.intent = control.ReturnIntent{}
	return nil
}

func (r *WaylandReceiver) send(ctx context.Context, kind string, x, y int32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	line := append(r.commandBuffer[:0], kind...)
	line = strconv.AppendInt(append(line, ' '), int64(x), 10)
	line = strconv.AppendInt(append(line, ' '), int64(y), 10)
	line = append(line, '\n')
	n, err := r.input.Write(line)
	if err == nil && n != len(line) {
		err = io.ErrShortWrite
	}
	if err != nil {
		r.stop()
		return err
	}
	const budget = 500 * time.Millisecond
	if r.ackTimer == nil {
		r.ackTimer = time.NewTimer(budget)
	} else {
		r.ackTimer.Reset(budget)
	}
	defer r.ackTimer.Stop()
	select {
	case message := <-r.messages:
		if message.kind == "ok" && message.x == 0 && message.y == 0 {
			return nil
		}
	case <-r.done:
	case <-ctx.Done():
	case <-r.ackTimer.C:
	}
	// No new command may consume an acknowledgement from an uncertain write.
	r.stop()
	return ErrInputInjection
}

// The InputAdapter still owns held-input bookkeeping and the return boundary.
// Its injection backend shares only this session's absolute cursor model.
type waylandDevice WaylandReceiver

func (d *waylandDevice) displayGeometry(context.Context) (DisplayGeometry, error) {
	return DisplayGeometry{Count: 1, Width: d.geometry.Width, Height: d.geometry.Height}, nil
}
func (d *waylandDevice) Move(ctx context.Context, x, y int32) error {
	_, _, err := d.MoveWithPosition(ctx, x, y)
	return err
}
func (d *waylandDevice) MoveWithPosition(ctx context.Context, x, y int32) (int32, int32, error) {
	r := (*WaylandReceiver)(d)
	if err := r.gate.LockContext(ctx); err != nil {
		return 0, 0, err
	}
	defer r.gate.Unlock()
	if !r.active {
		return 0, 0, ErrInputInjection
	}
	nx := clampWaylandCoordinate(r.x, x, r.geometry.Width)
	ny := clampWaylandCoordinate(r.y, y, r.geometry.Height)
	if err := r.send(ctx, "move", nx, ny); err != nil {
		return 0, 0, err
	}
	r.x, r.y = nx, ny
	return nx, ny, nil
}
func clampWaylandCoordinate(position, delta, size int32) int32 {
	return int32(max(0, min(int64(size)-1, int64(position)+int64(delta))))
}
func (d *waylandDevice) Wheel(ctx context.Context, x, y int32) error {
	return d.command(ctx, "wheel", x, y)
}
func (d *waylandDevice) Press(ctx context.Context, token control.PressedToken) error {
	return d.discrete(ctx, token, 1)
}
func (d *waylandDevice) Release(ctx context.Context, token control.PressedToken) error {
	return d.discrete(ctx, token, 0)
}
func (d *waylandDevice) discrete(ctx context.Context, token control.PressedToken, value int32) error {
	if err := token.Validate(); err != nil {
		return err
	}
	if token.Kind == control.PressedMouseButton {
		if err := validateMouseButton(token.Code); err != nil {
			return err
		}
		return d.command(ctx, "button", int32(token.Code)+271, value)
	}
	key := waylandReceiveKey(token.Code)
	if key == 0 {
		return nil
	} // No equivalent physical key on this backend.
	return d.command(ctx, "key", int32(key), value)
}
func (d *waylandDevice) command(ctx context.Context, kind string, x, y int32) error {
	r := (*WaylandReceiver)(d)
	if err := r.gate.LockContext(ctx); err != nil {
		return err
	}
	defer r.gate.Unlock()
	if !r.active {
		return ErrInputInjection
	}
	return r.send(ctx, kind, x, y)
}

func waylandReceiveKey(code uint32) uint32 {
	if waylandPhysicalKey(code) == code && code != 0 {
		return code
	}
	return waylandScanKeys[code]
}

var waylandScanKeys = func() map[uint32]uint32 {
	keys := make(map[uint32]uint32, len(waylandSpecialKeys))
	for evdev, scan := range waylandSpecialKeys {
		keys[scan] = evdev
	}
	return keys
}()
