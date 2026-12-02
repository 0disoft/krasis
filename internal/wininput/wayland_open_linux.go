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

func OpenWaylandPointer(ctx context.Context, edge control.ScreenEdge, rearm int32) (*WaylandPointer, error) {
	if !IsWaylandSession() {
		return nil, nil
	}
	if edge != control.ScreenEdgeLeft && edge != control.ScreenEdgeRight {
		return nil, control.ErrInvalidBoundaryConfig
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	root, stop := context.WithCancel(ctx)
	image, err := securefs.OpenTrustedExecutable(filepath.Dir(exe), "krasis-wayland-pointer")
	if err != nil {
		stop()
		return nil, fmt.Errorf("open Wayland pointer helper: %w", err)
	}
	defer image.Close()
	cmd := exec.CommandContext(root, "/proc/self/fd/3", string(edge), strconv.Itoa(int(rearm)))
	cmd.Args[0] = image.Name()
	cmd.ExtraFiles = []*os.File{image}
	cmd.Stderr = os.Stderr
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
	p := &WaylandPointer{edge: edge, rearm: rearm, input: in, events: make(chan pointerMessage), done: make(chan struct{}), stop: stop}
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
	select {
	case m := <-p.events:
		if m.kind == "ready" && m.x > int64(rearm) && m.x >= 3 && m.x <= 32767 && m.y >= 3 && m.y <= 32767 {
			p.size = DisplayGeometry{Count: 1, Width: int32(m.x), Height: int32(m.y)}
			return p, nil
		}
		err = ErrDisplayGeometryChanged
	case <-p.done:
		err = errors.Join(errors.New("Wayland capture unavailable or permission denied"), p.err)
	case <-ctx.Done():
		err = ctx.Err()
	case <-time.After(2 * time.Minute):
		err = errors.New("Wayland pointer permission timed out")
	}
	p.Close()
	return nil, err
}
