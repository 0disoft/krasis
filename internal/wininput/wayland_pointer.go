package wininput

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/0disoft/krasis/internal/control"
)

// WaylandPointer owns a compositor-approved pointer-only source session.
// The helper owns the EIS fd. Closing it also removes its pointer barrier.
type WaylandPointer struct {
	size    DisplayGeometry
	edge    control.ScreenEdge
	rearm   int32
	input   io.WriteCloser
	events  chan pointerMessage
	done    chan struct{}
	stop    context.CancelFunc
	err     error // published by closing done
	mu      sync.Mutex
	id      int64
	y       int32
	granted bool
	buttons uint32
}

type pointerMessage struct {
	kind string
	x, y int64
}

func parsePointerMessage(line string) (pointerMessage, error) {
	fields := strings.Fields(line)
	if len(fields) != 3 {
		return pointerMessage{}, errors.New("invalid Wayland helper message")
	}
	x, e1 := strconv.ParseInt(fields[1], 10, 64)
	y, e2 := strconv.ParseInt(fields[2], 10, 64)
	return pointerMessage{fields[0], x, y}, errors.Join(e1, e2)
}

func (p *WaylandPointer) Close() {
	p.stop()
	<-p.done
}
func (p *WaylandPointer) Done() <-chan struct{} { return p.done }
func (p *WaylandPointer) Geometry() DisplayGeometry {
	select {
	case <-p.done:
		return DisplayGeometry{}
	default:
		return p.size
	}
}
func (p *WaylandPointer) SourceCapture() SourceActivation { return p }
func (p *WaylandPointer) Activate() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.id == 0 || p.granted || p.buttons != 0 {
		return ErrSourceSession
	}
	if _, err := fmt.Fprintf(p.input, "grant %d\n", p.id); err != nil {
		return err
	}
	p.granted = true
	return nil
}
func (p *WaylandPointer) Active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.granted
}
func (p *WaylandPointer) Deactivate() { p.DeactivateProfile(nil) }
func (p *WaylandPointer) DeactivateProfile(ctx context.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.id == 0 {
		return
	}
	y := p.y
	if height := control.EdgeHeightFromContext(ctx); height != 0 {
		if v, err := height.Coordinate(0, p.size.Height); err == nil {
			y = v
		}
	}
	if _, err := fmt.Fprintf(p.input, "release %d %d\n", p.id, y); err != nil {
		p.stop()
	}
	p.id, p.granted, p.buttons = 0, false, 0
}

func (p *WaylandPointer) RunWithBoundary(ctx context.Context, s *SourceSession, b BoundaryObserver, ready func()) error {
	defer p.stop()
	if _, err := fmt.Fprintln(p.input, "enable"); err != nil {
		return err
	}
	if ready != nil {
		ready()
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.done:
			return errors.Join(errors.New("Wayland pointer capture ended"), p.err)
		case m := <-p.events:
			if err := p.observe(s, b, m); err != nil {
				return err
			}
		}
	}
}
func (p *WaylandPointer) observe(s *SourceSession, b BoundaryObserver, m pointerMessage) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if m.kind == "edge" {
		if p.id != 0 || m.x <= 0 || m.x > 1<<32-1 || m.y < 0 || m.y >= int64(p.size.Height) {
			return ErrSourceSession
		}
		p.id, p.y = m.x, int32(m.y)
		x, dx := int32(0), int32(-1)
		if p.edge == control.ScreenEdgeRight {
			x, dx = p.size.Width-1, 1
		}
		// A new compositor activation follows a release inside the screen.
		if err := ObserveBoundaryHeight(b, control.InputAction{Kind: control.InputPointerMove, DeltaX: -dx}, x-dx*p.rearm, 0); err != nil {
			return err
		}
		return ObserveBoundaryHeight(b, control.InputAction{Kind: control.InputPointerMove, DeltaX: dx}, x, control.NormalizeEdgeHeight(p.y, 0, p.size.Height))
	}
	// Ignore events already in the pipe when a lease returned.
	if p.id == 0 {
		return nil
	}
	if m.x < -control.MaxInputDelta || m.x > control.MaxInputDelta || m.y < -control.MaxInputDelta || m.y > control.MaxInputDelta {
		return ErrSourceSession
	}
	var a control.InputAction
	switch m.kind {
	case "move", "wheel":
		a = control.InputAction{Kind: control.InputPointerMove, DeltaX: int32(m.x), DeltaY: int32(m.y)}
		if m.kind == "wheel" {
			a.Kind = control.InputWheel
		}
	case "button":
		if m.x < 1 || m.x > 5 || (m.y != 0 && m.y != 1) {
			return ErrSourceSession
		}
		bit := uint32(1) << m.x
		if m.y == 1 {
			if p.buttons&bit != 0 {
				return nil
			}
			p.buttons |= bit
			a.Kind = control.InputButtonDown
		} else {
			if p.buttons&bit == 0 {
				return nil
			}
			p.buttons &^= bit
			a.Kind = control.InputButtonUp
		}
		a.Code = uint32(m.x)
	default:
		return ErrSourceSession
	}
	if !p.granted || !s.Active() {
		return nil
	}
	if !s.Offer(a) && s.Active() {
		return ErrSourceSession
	}
	return nil
}
