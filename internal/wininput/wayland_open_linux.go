package wininput

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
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
	var primary control.EdgeSpan
	if len(bands) != 0 {
		primary = bands[0]
	}
	return OpenWaylandPointerWithAlternate(ctx, edge, rearm, primary, permission, WaylandAlternate{})
}

func OpenWaylandPointerWithAlternate(ctx context.Context, edge control.ScreenEdge, rearm int32, band control.EdgeSpan, permission func(bool), alternate WaylandAlternate) (*WaylandPointer, error) {
	return OpenWaylandMonitor(ctx, edge, rearm, band, permission, alternate, "")
}
func OpenWaylandMonitor(ctx context.Context, edge control.ScreenEdge, rearm int32, band control.EdgeSpan, permission func(bool), alternate WaylandAlternate, slot control.ScreenEdge) (*WaylandPointer, error) {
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
	if p := resumePackagePointer(ctx, image, edge, rearm, band, alternate, slot); p != nil {
		return p, nil
	}
	return openWaylandPointerConfigured(ctx, image, edge, rearm, permission, band, alternate, slot)
}

func openWaylandPointer(ctx context.Context, image *os.File, edge control.ScreenEdge, rearm int32, permission func(bool), bands ...control.EdgeSpan) (*WaylandPointer, error) {
	var band control.EdgeSpan
	if len(bands) != 0 {
		band = bands[0]
	}
	return openWaylandPointerConfigured(ctx, image, edge, rearm, permission, band, WaylandAlternate{}, "")
}

func openWaylandPointerConfigured(ctx context.Context, image *os.File, edge control.ScreenEdge, rearm int32, permission func(bool), band control.EdgeSpan, alternate WaylandAlternate, slot control.ScreenEdge) (*WaylandPointer, error) {
	// The session cancels first and waits for its input workers to release the
	// lease and pause the barrier. Close retires the helper after that cleanup.
	// Killing the helper on parent cancellation races the pause acknowledgement.
	root, stop := context.WithCancel(context.WithoutCancel(ctx))
	args := []string{string(edge), strconv.Itoa(int(rearm))}
	if band != (control.EdgeSpan{}) && !band.Valid() ||
		alternate != (WaylandAlternate{}) && (!alternate.Edge.Valid() || alternate.Edge == edge ||
			alternate.Rearm < 1 || alternate.Rearm > 32766 || alternate.Band != (control.EdgeSpan{}) && !alternate.Band.Valid()) {
		stop()
		return nil, control.ErrInvalidBoundaryConfig
	}
	if band != (control.EdgeSpan{}) || alternate.Edge.Valid() {
		args = append(args, strconv.Itoa(int(band.Start)), strconv.Itoa(int(band.End)))
	}
	if alternate.Edge.Valid() {
		args = append(args, string(alternate.Edge), strconv.Itoa(int(alternate.Rearm)),
			strconv.Itoa(int(alternate.Band.Start)), strconv.Itoa(int(alternate.Band.End)))
	}
	if DualMonitorPreview {
		args = append(args, "--dual-monitor")
	}
	cmd := exec.CommandContext(root, "/proc/self/fd/3", args...)
	cmd.Args[0] = image.Name()
	cmd.ExtraFiles = []*os.File{image}
	cmd.Stderr = os.Stderr
	cmd.Env = append(cmd.Environ(), "KRASIS_WAYLAND_HEALTH=1")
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
	p := &WaylandPointer{slot: slot, edge: edge, band: band, alternate: alternate, rearm: rearm, input: in, events: make(chan pointerMessage), done: make(chan struct{}), stop: stop}
	p.watchHelper(root, in, out, cmd.Wait, cmd.Process.Pid)
	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()
	if err := p.waitForWaylandReady(ctx, timer.C, permission); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func (p *WaylandPointer) watchHelper(root context.Context, in io.WriteCloser, out io.ReadCloser, wait func() error, pid int) {
	p.packagePause = func(ctx context.Context) bool { return parkPackagePointer(ctx, p, pid, in, out) }
	go func() {
		defer close(p.done)
		defer p.retire()
		defer out.Close()
		defer in.Close()
		scanner := bufio.NewScanner(out)
	read:
		for scanner.Scan() {
			m, e := parsePointerMessage(scanner.Text())
			if e != nil {
				p.err = e
				p.retire()
				break
			}
			if m == (pointerMessage{kind: "geometry_changed"}) && DualMonitorPreview {
				p.geometryChanged.Store(true)
				break
			}
			select {
			case p.events <- m:
			case <-root.Done():
				break read
			}
		}
		p.err = errors.Join(p.err, scanner.Err(), wait())
	}()
}

func (p *WaylandPointer) waitForWaylandReady(ctx context.Context, timeout <-chan time.Time, permission func(bool)) error {
	waiting := false
	var zones waylandMonitorZones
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
			case "alternate_unavailable":
				p.alternate = WaylandAlternate{}
			case "zone_origin", "zone_extent":
				if !DualMonitorPreview || !zones.add(m) {
					return ErrDisplayGeometryChanged
				}
				if zones.messages == 4 {
					index, ok := control.SelectMonitorEdge(zones.rects, p.edge, p.slot)
					if !ok {
						return ErrUnsupportedInput
					}
					p.size = dualDisplayGeometry(zones.rects, index, [2]uint32{})
					p.alternate = WaylandAlternate{}
					if _, err := fmt.Fprintf(p.input, "select %d\n", index); err != nil {
						return err
					}
				}
			case "ready":
				if m.x < 3 || m.x > 32767 || m.y < 3 || m.y > 32767 {
					return ErrDisplayGeometryChanged
				}
				axis, _ := p.edge.Axis(int32(m.x), int32(m.y))
				if axis <= p.rearm {
					return ErrDisplayGeometryChanged
				}
				if p.alternate.Edge.Valid() {
					extent, _ := p.alternate.Edge.Axis(int32(m.x), int32(m.y))
					if extent <= p.alternate.Rearm {
						return ErrDisplayGeometryChanged
					}
				}
				switch zones.messages {
				case 0:
					p.size = DisplayGeometry{Count: 1, Width: int32(m.x), Height: int32(m.y)}
				case 4:
					if p.size.Width != int32(m.x) || p.size.Height != int32(m.y) {
						return ErrDisplayGeometryChanged
					}
				default:
					return ErrDisplayGeometryChanged
				}
				return nil
			default:
				return ErrDisplayGeometryChanged
			}
		case <-p.done:
			if p.DisplayChanged() {
				return ErrDisplayGeometryChanged
			}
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

type waylandMonitorZones struct {
	rects    [2]control.MonitorRect
	messages int
}

func (zones *waylandMonitorZones) add(m pointerMessage) bool {
	if zones.messages >= 4 || m.x < math.MinInt32 || m.x > math.MaxInt32 || m.y < math.MinInt32 || m.y > math.MaxInt32 {
		return false
	}
	r := &zones.rects[zones.messages/2]
	switch {
	case zones.messages%2 == 0 && m.kind == "zone_origin":
		r.Left, r.Top = int32(m.x), int32(m.y)
	case zones.messages%2 == 1 && m.kind == "zone_extent":
		r.Width, r.Height = int32(m.x), int32(m.y)
		if !r.Valid() || r.Width > 32767 || r.Height > 32767 {
			return false
		}
	default:
		return false
	}
	zones.messages++
	return true
}
