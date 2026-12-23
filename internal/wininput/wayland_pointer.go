package wininput

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/cleanupresult"
	"github.com/0disoft/krasis/internal/control"
)

// Leave room to pause before the helper's three-second capture watchdog.
const waylandGrantWait = 2 * time.Second

var errWaylandGrantTimeout = errors.New("Wayland boundary grant timed out")

var ErrWaylandPermissionExpired = errors.New("Wayland input permission request expired")

type WaylandAlternate struct {
	Edge  control.ScreenEdge
	Rearm int32
	Band  control.EdgeSpan
}

// A pointer becomes visible to a transport only after the initial ready
// response. A parked helper belongs to the package handoff, not a transport.
const (
	captureReady uint32 = iota
	captureArming
	captureArmed
	capturePausing
	capturePaused
	captureParked
	captureClosed
)

// WaylandPointer owns a compositor-approved input source session.
// The helper owns the EIS fd. Closing it also removes its pointer barrier.
type WaylandPointer struct {
	phase           atomic.Uint32
	retireOnce      sync.Once
	packagePause    func(context.Context) bool
	doublePush      bool
	firstPush       time.Time
	slot            control.ScreenEdge
	size            DisplayGeometry
	geometryChanged atomic.Bool
	edge            control.ScreenEdge
	band            control.EdgeSpan
	alternate       WaylandAlternate
	rearm           int32
	input           io.WriteCloser
	events          chan pointerMessage
	done            chan struct{}
	stop            context.CancelFunc
	err             error // published by closing done
	mu              sync.Mutex
	id              int64
	y               int32
	granted         bool
	buttons         uint32
	emergency       EmergencyReleaseDetector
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

// Configure before RunWithBoundary. A portal must release its first
// activation immediately so the compositor can deliver a second push.
func (p *WaylandPointer) RequireDoublePush() { p.doublePush = true }

func (p *WaylandPointer) retire() {
	p.phase.Store(captureClosed)
	p.retireOnce.Do(p.stop)
}

func (p *WaylandPointer) claim(next uint32) bool {
	return p.phase.CompareAndSwap(captureReady, next) || p.phase.CompareAndSwap(capturePaused, next)
}

func (p *WaylandPointer) Close() {
	p.retire()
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

// DisplayChanged is true only after a zone notification and clean helper exit.
func (p *WaylandPointer) DisplayChanged() bool {
	select {
	case <-p.done:
		return p.geometryChanged.Load() && p.err == nil
	default:
		return false
	}
}

func (p *WaylandPointer) HasAlternate() bool              { return p.alternate.Edge.Valid() }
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
	along := p.y
	_, span := p.edge.Axis(p.size.Width, p.size.Height)
	if height := control.EdgeHeightFromContext(ctx); height != 0 {
		if v, err := height.Coordinate(0, span); err == nil {
			along = v
		}
	}
	if _, err := fmt.Fprintf(p.input, "release %d %d\n", p.id, along); err != nil {
		p.retire()
	}
	p.id, p.granted, p.buttons = 0, false, 0
	p.emergency.reset()
}

func (p *WaylandPointer) RunWithBoundary(ctx context.Context, s *SourceSession, b BoundaryObserver, ready func()) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.claim(captureArming) {
		return ErrSourceSession
	}
	// The outer runner owns the approved portal. Each transport attempt only
	// arms capture, then drains its events up to the pause fence on retirement.
	if _, err = fmt.Fprintln(p.input, "enable"); err != nil {
		if p.DisplayChanged() {
			return p.captureEnded(ctx)
		}
		p.retire()
		return err
	}
	defer func() {
		if !p.phase.CompareAndSwap(captureArmed, capturePausing) && !p.phase.CompareAndSwap(captureArming, capturePausing) {
			return
		}
		held, pauseErr := p.pauseWithReceipt()
		if pauseErr != nil {
			p.retire()
			err = errors.Join(err, pauseErr)
		} else if p.DisplayChanged() {
			p.retire()
		} else if p.phase.CompareAndSwap(capturePausing, capturePaused) {
			// A pause proves release of the grab, but a held key requires
			// a full reconnect rather than in-place capture replacement.
			if held && err == ErrCaptureUnresponsive {
				err = cleanupresult.Confirm(errors.New("Wayland capture stalled with input held"))
			} else if err == errWaylandGrantTimeout || err == ErrCaptureUnresponsive {
				err = cleanupresult.Confirm(err)
			}
		}
	}()
	armed := time.NewTimer(2 * time.Second)
	defer armed.Stop()
enabled:
	for {
		select {
		case m := <-p.events:
			switch m {
			case pointerMessage{kind: "enabled"}:
				break enabled
			case pointerMessage{kind: "alternate_unavailable"}:
				// The compositor retained the original barrier.
			default:
				return ErrSourceSession
			}
		case <-p.done:
			return p.captureEnded(ctx)
		case <-ctx.Done():
			return ctx.Err()
		case <-armed.C:
			return errors.New("Wayland capture enable timed out")
		}
	}
	armed.Stop()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.phase.CompareAndSwap(captureArming, captureArmed) {
		return ErrSourceSession
	}
	if ready != nil {
		ready()
	}
	// Legacy helpers never send alive. Only monitor an opted-in main loop.
	var health *time.Timer
	var deadline <-chan time.Time
	defer func() {
		if health != nil {
			health.Stop()
		}
	}()
	var grantDeadline <-chan time.Time
	for {
		select {
		case <-deadline:
			p.mu.Lock()
			pending := p.id != 0 && !p.granted
			p.mu.Unlock()
			if !pending {
				return ErrCaptureUnresponsive
			}
			// A pending handoff has its own grant timeout. Keep monitoring
			// if the grant succeeds before that deadline.
			health.Reset(2 * time.Second)
		case <-grantDeadline:
			grantDeadline = nil
			p.mu.Lock()
			pending := p.id != 0 && !p.granted
			if pending {
				p.id = 0 // A late Activate must not race the pause.
			}
			p.mu.Unlock()
			if pending {
				return errWaylandGrantTimeout
			}
		case <-ctx.Done():
			return ctx.Err()
		case <-p.done:
			return p.captureEnded(ctx)
		case m := <-p.events:
			if m == (pointerMessage{kind: "alive"}) {
				if health == nil {
					health = time.NewTimer(2 * time.Second)
					deadline = health.C
				} else {
					health.Reset(2 * time.Second)
				}
				continue
			}
			if err := p.observe(s, b, m); err != nil {
				return err
			}
			if m.kind == "edge" {
				armed.Reset(waylandGrantWait)
				grantDeadline = armed.C
			}
		}
	}
}

func (p *WaylandPointer) captureEnded(ctx context.Context) error {
	if !p.DisplayChanged() {
		return errors.Join(errors.New("Wayland pointer capture ended"), p.err)
	}
	// The product runner observes the same helper exit and owns the
	// display transition. Return its cancellation after it retires the lease.
	wait := time.NewTimer(time.Second)
	defer wait.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-wait.C:
		return ErrDisplayGeometryChanged
	}
}

func (p *WaylandPointer) pauseCapture() error {
	_, err := p.pauseWithReceipt()
	return err
}
func (p *WaylandPointer) pauseWithReceipt() (bool, error) {
	p.mu.Lock()
	held := p.buttons != 0
	_, err := fmt.Fprintln(p.input, "pause")
	p.id, p.granted, p.buttons = 0, false, 0
	p.firstPush = time.Time{}
	p.emergency.reset()
	p.mu.Unlock()
	// A zone notification may still be buffered when a preview pipe closes.
	if err != nil && !DualMonitorPreview {
		return held, err
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case m := <-p.events:
			if m == (pointerMessage{kind: "held"}) {
				held = true
			}
			if err == nil && m == (pointerMessage{kind: "paused"}) {
				return held, nil
			}
		case <-p.done:
			if p.DisplayChanged() {
				return held, nil
			}
			return held, errors.Join(errors.New("Wayland capture closed before pause"), err, p.err)
		case <-timer.C:
			return held, errors.Join(errors.New("Wayland capture pause timed out"), err)
		}
	}
}

func (p *WaylandPointer) observe(s *SourceSession, b BoundaryObserver, m pointerMessage) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if m.kind == "alternate" {
		edge := p.alternate.Edge
		_, span := edge.Axis(p.size.Width, p.size.Height)
		if p.id != 0 || !edge.Valid() || m.x != 2 || m.y < 0 || m.y >= int64(span) {
			return ErrSourceSession
		}
		height := control.NormalizeEdgeHeight(int32(m.y), 0, span)
		config := control.BoundaryConfig{Edge: edge, ScreenWidth: p.size.Width, ScreenHeight: p.size.Height, AvoidCorners: true, EdgeSpan: p.alternate.Band}
		if observer, ok := b.(interface{ ObserveAlternateEdge(control.EdgeHeight) }); ok && config.AllowsEntryHeight(height) {
			observer.ObserveAlternateEdge(height)
		}
		return nil
	}
	if m.kind == "edge" {
		extent, span := p.edge.Axis(p.size.Width, p.size.Height)
		if p.id != 0 || m.x <= 0 || m.x > 1<<32-1 || m.y < 0 || m.y >= int64(span) {
			return ErrSourceSession
		}
		along := int32(m.y)
		anchor := control.NormalizeEdgeHeight(along, 0, span)
		allowed := (control.BoundaryConfig{Edge: p.edge, ScreenWidth: p.size.Width, ScreenHeight: p.size.Height, AvoidCorners: true, EdgeSpan: p.band}).AllowsEntryHeight(anchor)
		if p.doublePush {
			now := time.Now()
			if !allowed {
				p.firstPush = time.Time{}
			} else if p.firstPush.IsZero() || now.Sub(p.firstPush) > 650*time.Millisecond {
				p.firstPush = now
				allowed = false
			} else {
				p.firstPush = time.Time{}
			}
		}
		if !allowed {
			// A diagonal movement may be reported just outside the configured
			// barrier segment. Return the compositor grab without a lease.
			if _, err := fmt.Fprintf(p.input, "release %d %d\n", m.x, along); err != nil {
				p.retire()
				return err
			}
			return nil
		}
		p.id, p.y = m.x, along
		origin, _ := p.edge.Axis(p.size.Left, p.size.Top)
		normal, direction := origin, int32(-1)
		if !p.edge.Low() {
			normal, direction = origin+extent-1, 1
		}
		dx, dy := p.edge.Point(direction, 0)
		// A new compositor activation follows a release inside the screen.
		if err := ObserveBoundaryHeight(b, control.InputAction{Kind: control.InputPointerMove, DeltaX: -dx, DeltaY: -dy}, normal-direction*p.rearm, 0); err != nil {
			return err
		}
		return ObserveBoundaryHeight(b, control.InputAction{Kind: control.InputPointerMove, DeltaX: dx, DeltaY: dy}, normal, anchor)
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
	case "key":
		if m.x < 1 || m.x > 767 || (m.y != 0 && m.y != 1) {
			return ErrSourceSession
		}
		if !p.granted || !s.Active() {
			return nil
		}
		code := waylandPhysicalKey(uint32(m.x))
		if code == 0 {
			return nil
		}
		a = control.InputAction{Kind: control.InputKeyUp, Code: code}
		if m.y == 1 {
			a.Kind = control.InputKeyDown
		}
		if p.emergency.Observe(a) {
			return ErrEmergencyRelease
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

// libei delivers Linux evdev key codes. Standard AT keys through KP decimal
// match set 1. Extended keys require the same E0 flag as Windows raw input.
func waylandPhysicalKey(key uint32) uint32 {
	if (key >= 1 && key <= 83) || (key >= 86 && key <= 88) {
		return key
	}
	return waylandSpecialKeys[key]
}

var waylandSpecialKeys = map[uint32]uint32{
	89: 0x73, 90: 0x78, 91: 0x77, 92: 0x79, 93: 0x70, 94: 0x7b, 124: 0x7d,
	96: 0x1001c, 97: 0x1001d, 98: 0x10035, 99: 0x10037, 100: 0x10038,
	102: 0x10047, 103: 0x10048, 104: 0x10049, 105: 0x1004b, 106: 0x1004d,
	107: 0x1004f, 108: 0x10050, 109: 0x10051, 110: 0x10052, 111: 0x10053,
	122: 0xf2, 123: 0xf1, 125: 0x1005b, 126: 0x1005c, 127: 0x1005d,
}
