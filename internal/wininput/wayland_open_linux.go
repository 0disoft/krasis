package wininput

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/securefs"
)

func IsWaylandSession() bool {
	return strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland") || os.Getenv("WAYLAND_DISPLAY") != ""
}

func OpenWaylandPointer(ctx context.Context, edge control.ScreenEdge, rearm int32, permission func(bool), bands ...control.EdgeSpan) (*WaylandPointer, error) {
	if !IsWaylandSession() {
		return nil, nil
	}
	if !edge.Valid() {
		return nil, control.ErrInvalidBoundaryConfig
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	image, err := securefs.OpenTrustedExecutable(filepath.Dir(exe), "krasis-wayland-pointer")
	if err != nil {
		return nil, fmt.Errorf("open Wayland pointer helper: %w", err)
	}
	defer image.Close()
	return openWaylandPointer(ctx, image, edge, rearm, permission, bands...)
}

func openWaylandPointer(ctx context.Context, image *os.File, edge control.ScreenEdge, rearm int32, permission func(bool), bands ...control.EdgeSpan) (*WaylandPointer, error) {
	// The session cancels first and waits for its input workers to release the
	// lease and pause the barrier. Close retires the helper after that cleanup.
	// Killing the helper on parent cancellation races the pause acknowledgement.
	root, stop := context.WithCancel(context.WithoutCancel(ctx))
	args := []string{string(edge), strconv.Itoa(int(rearm))}
	var band control.EdgeSpan
	if len(bands) > 0 {
		band = bands[0]
	}
	if band != (control.EdgeSpan{}) {
		if !band.Valid() {
			stop()
			return nil, control.ErrInvalidBoundaryConfig
		}
		args = append(args, strconv.Itoa(int(band.Start)), strconv.Itoa(int(band.End)))
	}
	cmd := exec.CommandContext(root, "/proc/self/fd/3", args...)
	cmd.Args[0] = image.Name()
	cmd.ExtraFiles = []*os.File{image}
	cmd.Stderr = os.Stderr
	if permission != nil {
		cmd.Env = append(cmd.Environ(), "KRASIS_WAYLAND_REPORT_PERMISSION=1")
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		stop()
		return nil, err
	}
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
		return nil, fmt.Errorf("start Wayland pointer helper: %w", err)
	}
	p := &WaylandPointer{edge: edge, band: band, rearm: rearm, input: in, events: make(chan pointerMessage), done: make(chan struct{}), stop: stop}
	go func() {
		defer close(p.done)
		defer in.Close()
		scanner := bufio.NewScanner(out)
	read:
		for scanner.Scan() {
			m, e := parsePointerMessage(scanner.Text())
			if e != nil {
				p.err = e
				stop()
				break
			}
			select {
			case p.events <- m:
			case <-root.Done():
				break read
			}
		}
		p.err = errors.Join(p.err, scanner.Err(), cmd.Wait())
	}()
	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()
	if err := p.waitForWaylandReady(ctx, timer.C, permission); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func (p *WaylandPointer) waitForWaylandReady(ctx context.Context, timeout <-chan time.Time, permission func(bool)) error {
	waiting := false
	report := func(pending bool) {
		if permission != nil && waiting != pending {
			permission(pending)
		}
		waiting = pending
	}
	defer report(false)
	for {
		select {
		case m := <-p.events:
			switch m.kind {
			case "permission_pending":
				report(true)
			case "permission_finished":
				report(false)
			case "ready":
				if m.x < 3 || m.x > 32767 || m.y < 3 || m.y > 32767 {
					return ErrDisplayGeometryChanged
				}
				axis, _ := p.edge.Axis(int32(m.x), int32(m.y))
				if axis <= p.rearm {
					return ErrDisplayGeometryChanged
				}
				p.size = DisplayGeometry{Count: 1, Width: int32(m.x), Height: int32(m.y)}
				return nil
			default:
				return ErrDisplayGeometryChanged
			}
		case <-p.done:
			return errors.Join(errors.New("Wayland capture unavailable or permission denied"), p.err)
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout:
			if err := ctx.Err(); err != nil {
				return err
			}
			if waiting {
				return ErrWaylandPermissionExpired
			}
			return errors.New("Wayland pointer preparation timed out")
		}
	}
}
