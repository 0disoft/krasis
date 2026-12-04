package control

import (
	"errors"
	"fmt"
	"time"
)

type ScreenEdge string

const (
	ScreenEdgeLeft  ScreenEdge = "LEFT"
	ScreenEdgeRight ScreenEdge = "RIGHT"
)

var ErrInvalidBoundaryConfig = errors.New("invalid screen boundary configuration")

type BoundaryConfig struct {
	Edge          ScreenEdge
	ScreenLeft    int32
	ScreenWidth   int32
	ActivationGap int32
	RearmDistance int32
	AvoidCorners  bool
}

type BoundaryIntent struct {
	Edge      ScreenEdge
	X         int32
	Height    EdgeHeight
	DecidedAt time.Time `json:"-"`
}

type BoundaryDetector struct {
	config  BoundaryConfig
	right   int32
	armed   bool
	pressed PressedState
}

func NewBoundaryDetector(config BoundaryConfig) (*BoundaryDetector, error) {
	if config.Edge != ScreenEdgeLeft && config.Edge != ScreenEdgeRight {
		return nil, fmt.Errorf("%w: edge must be LEFT or RIGHT", ErrInvalidBoundaryConfig)
	}
	if config.ScreenWidth <= 1 {
		return nil, fmt.Errorf("%w: screen width must be greater than one", ErrInvalidBoundaryConfig)
	}
	if config.ActivationGap < 0 || config.ActivationGap >= config.ScreenWidth {
		return nil, fmt.Errorf("%w: activation gap is outside the screen", ErrInvalidBoundaryConfig)
	}
	if config.RearmDistance <= config.ActivationGap || config.RearmDistance >= config.ScreenWidth {
		return nil, fmt.Errorf("%w: rearm distance must be greater than activation gap and inside the screen", ErrInvalidBoundaryConfig)
	}
	right := int64(config.ScreenLeft) + int64(config.ScreenWidth) - 1
	if right > int64(^uint32(0)>>1) || right < -int64(^uint32(0)>>1)-1 {
		return nil, fmt.Errorf("%w: screen coordinates overflow int32", ErrInvalidBoundaryConfig)
	}
	return &BoundaryDetector{config: config, right: int32(right), armed: true}, nil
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
	detector.rearm(pointerX)
	if !detector.armed || detector.pressed.Count() != 0 || !detector.reached(pointerX, action.DeltaX) || !detector.config.AllowsEntryHeight(height) {
		return BoundaryIntent{}, false, nil
	}
	detector.armed = false
	return BoundaryIntent{Edge: detector.config.Edge, X: pointerX}, true, nil
}

// Keep the outer two percent of the edge available to the local desktop.
// A source without vertical coordinates retains its existing behavior.
func (config BoundaryConfig) AllowsEntryHeight(height EdgeHeight) bool {
	const margin = EdgeHeight(edgeHeightScale / 50)
	return !config.AvoidCorners || height == 0 || (height > margin && height <= EdgeHeight(edgeHeightScale+1)-margin)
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

func (detector *BoundaryDetector) reached(pointerX, deltaX int32) bool {
	left := detector.config.ScreenLeft
	right := detector.right
	switch detector.config.Edge {
	case ScreenEdgeLeft:
		return pointerX <= left+detector.config.ActivationGap && deltaX < 0
	case ScreenEdgeRight:
		return pointerX >= right-detector.config.ActivationGap && deltaX > 0
	default:
		return false
	}
}

func (detector *BoundaryDetector) rearm(pointerX int32) {
	if detector.armed {
		return
	}
	left := detector.config.ScreenLeft
	right := detector.right
	if detector.config.Edge == ScreenEdgeLeft && pointerX >= left+detector.config.RearmDistance {
		detector.armed = true
	}
	if detector.config.Edge == ScreenEdgeRight && pointerX <= right-detector.config.RearmDistance {
		detector.armed = true
	}
}
