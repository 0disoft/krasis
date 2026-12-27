package control

import (
	"errors"
	"fmt"
	"time"
)

type ScreenEdge string

const (
	ScreenEdgeLeft   ScreenEdge = "LEFT"
	ScreenEdgeRight  ScreenEdge = "RIGHT"
	ScreenEdgeTop    ScreenEdge = "TOP"
	ScreenEdgeBottom ScreenEdge = "BOTTOM"
)

func (e ScreenEdge) Vertical() bool { return e == ScreenEdgeTop || e == ScreenEdgeBottom }
func (e ScreenEdge) Low() bool      { return e == ScreenEdgeLeft || e == ScreenEdgeTop }
func (e ScreenEdge) Valid() bool    { return e == ScreenEdgeLeft || e == ScreenEdgeRight || e.Vertical() }

func (e ScreenEdge) Opposite() ScreenEdge {
	switch e {
	case ScreenEdgeLeft:
		return ScreenEdgeRight
	case ScreenEdgeRight:
		return ScreenEdgeLeft
	case ScreenEdgeTop:
		return ScreenEdgeBottom
	case ScreenEdgeBottom:
		return ScreenEdgeTop
	}
	return ""
}

// Axis returns the coordinate normal to the edge, then the coordinate along it.
func (e ScreenEdge) Axis(x, y int32) (normal, along int32) {
	if e.Vertical() {
		return y, x
	}
	return x, y
}

func (e ScreenEdge) Point(normal, along int32) (x, y int32) {
	if e.Vertical() {
		return along, normal
	}
	return normal, along
}

var ErrInvalidBoundaryConfig = errors.New("invalid screen boundary configuration")

type BoundaryConfig struct {
	Gesture       string
	Edge          ScreenEdge
	ScreenLeft    int32
	ScreenWidth   int32
	ScreenTop     int32
	ScreenHeight  int32
	ActivationGap int32
	RearmDistance int32
	AvoidCorners  bool
	EdgeSpan      EdgeSpan
}

type BoundaryIntent struct {
	Edge          ScreenEdge
	X             int32 // Coordinate normal to Edge (Y for TOP/BOTTOM).
	Height        EdgeHeight
	DecidedAt     time.Time `json:"-"`
	ContinuedFrom time.Time `json:"-"` // Local timing only, for the original push.
}

type BoundaryDetector struct {
	pending     time.Time
	config      BoundaryConfig
	origin, end int32
	armed       bool
	pressed     PressedState
}

func (config BoundaryConfig) AxisBounds() (origin, extent int32) {
	if config.Edge.Vertical() {
		return config.ScreenTop, config.ScreenHeight
	}
	return config.ScreenLeft, config.ScreenWidth
}

func NewBoundaryDetector(config BoundaryConfig) (*BoundaryDetector, error) {
	if config.Gesture != "" && config.Gesture != "double" && config.Gesture != "hold" {
		return nil, ErrInvalidBoundaryConfig
	}
	if !config.Edge.Valid() {
		return nil, fmt.Errorf("%w: unsupported edge", ErrInvalidBoundaryConfig)
	}
	if config.EdgeSpan != (EdgeSpan{}) {
		_, span := config.Edge.Axis(config.ScreenWidth, config.ScreenHeight)
		if _, _, ok := config.EdgeSpan.PixelBounds(span); !ok {
			return nil, fmt.Errorf("%w: unsupported edge segment", ErrInvalidBoundaryConfig)
		}
	}
	origin, extent := config.AxisBounds()
	if extent <= 1 {
		return nil, fmt.Errorf("%w: normal extent must be greater than one", ErrInvalidBoundaryConfig)
	}
	if config.ActivationGap < 0 || config.ActivationGap >= extent {
		return nil, fmt.Errorf("%w: activation gap is outside the screen", ErrInvalidBoundaryConfig)
	}
	if config.RearmDistance <= config.ActivationGap || config.RearmDistance >= extent {
		return nil, fmt.Errorf("%w: rearm distance must be greater than activation gap and inside the screen", ErrInvalidBoundaryConfig)
	}
	right := int64(origin) + int64(extent) - 1
	if right > int64(^uint32(0)>>1) || right < -int64(^uint32(0)>>1)-1 {
		return nil, fmt.Errorf("%w: screen coordinates overflow int32", ErrInvalidBoundaryConfig)
	}
	return &BoundaryDetector{config: config, origin: origin, end: int32(right), armed: true}, nil
}

func (detector *BoundaryDetector) Observe(action InputAction, pointerX int32) (BoundaryIntent, bool, error) {
	return detector.observe(action, pointerX, 0)
}

func (detector *BoundaryDetector) observe(action InputAction, pointerX int32, height EdgeHeight) (BoundaryIntent, bool, error) {
	if detector == nil {
		return BoundaryIntent{}, false, errors.New("boundary detector is required")
	}
	if err := action.Validate(); err != nil {
		return BoundaryIntent{}, false, err
	}
	if token, pressed, discrete := action.PressedToken(); discrete {
		detector.pending = time.Time{}
		if pressed {
			if _, err := detector.pressed.RecordPress(token); err != nil {
				return BoundaryIntent{}, false, err
			}
		} else {
			if _, err := detector.pressed.RecordRelease(token); err != nil {
				return BoundaryIntent{}, false, err
			}
		}
		return BoundaryIntent{}, false, nil
	}
	if action.Kind != InputPointerMove {
		return BoundaryIntent{}, false, nil
	}
	delta, _ := detector.config.Edge.Axis(action.DeltaX, action.DeltaY)
	detector.rearm(pointerX)
	if detector.config.Gesture == "hold" && !detector.reached(pointerX, delta) {
		detector.pending = time.Time{}
	}
	if !detector.armed || detector.pressed.Count() != 0 || !detector.reached(pointerX, delta) {
		return BoundaryIntent{}, false, nil
	}
	height, allowed := detector.config.entryHeight(height)
	if !allowed {
		detector.pending = time.Time{}
		return BoundaryIntent{}, false, nil
	}
	if detector.config.Gesture != "" && !detector.acceptGesture(time.Now()) {
		return BoundaryIntent{}, false, nil
	}
	detector.armed = false
	return BoundaryIntent{Edge: detector.config.Edge, X: pointerX, Height: height}, true, nil
}

// Keep the outer two percent of the edge available to the local desktop.
// A source without an along-edge coordinate retains its existing behavior.
func (config BoundaryConfig) AllowsEntryHeight(height EdgeHeight) bool {
	_, ok := config.entryHeight(height)
	return ok
}

func (config BoundaryConfig) entryHeight(height EdgeHeight) (EdgeHeight, bool) {
	if config.EdgeSpan != (EdgeSpan{}) {
		_, span := config.Edge.Axis(config.ScreenWidth, config.ScreenHeight)
		return config.EdgeSpan.Capture(height, span)
	}
	const margin = EdgeHeight(edgeHeightScale / 50)
	return height, !config.AvoidCorners || height == 0 || (height > margin && height <= EdgeHeight(edgeHeightScale+1)-margin)
}

func (detector *BoundaryDetector) Armed() bool {
	return detector != nil && detector.armed
}

func (detector *BoundaryDetector) PressedCount() int {
	if detector == nil {
		return 0
	}
	return detector.pressed.Count()
}

func (detector *BoundaryDetector) reached(normal, delta int32) bool {
	if detector.config.Edge.Low() {
		return normal <= detector.origin+detector.config.ActivationGap && delta < 0
	}
	return normal >= detector.end-detector.config.ActivationGap && delta > 0
}

func (detector *BoundaryDetector) rearm(normal int32) {
	if detector.config.Edge.Low() {
		detector.armed = detector.armed || normal >= detector.origin+detector.config.RearmDistance
	} else {
		detector.armed = detector.armed || normal <= detector.end-detector.config.RearmDistance
	}
}

// RecordDoublePush consumes a matching second push or starts a new pair.
// Callers admit only distinct pushes at an eligible edge.
func RecordDoublePush(first *time.Time, now time.Time) bool {
	if first.IsZero() || now.Sub(*first) > 650*time.Millisecond {
		*first = now
		return false
	}
	*first = time.Time{}
	return true
}

// No delayed callbacks. The final sample must itself be a valid outward push.
func (d *BoundaryDetector) acceptGesture(now time.Time) bool {
	switch d.config.Gesture {
	case "double":
		if RecordDoublePush(&d.pending, now) {
			return true
		}
		d.armed = false // another push requires a full retreat
		return false
	case "hold":
		elapsed := now.Sub(d.pending)
		if d.pending.IsZero() || elapsed > 500*time.Millisecond {
			d.pending = now
			return false
		}
		if elapsed < 180*time.Millisecond {
			return false
		}
	}
	d.pending = time.Time{}
	return true
}
