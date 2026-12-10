package control

import (
	"errors"
	"time"
)

const BoundaryIntentQueueCapacity = 1

var ErrBoundaryIntentQueueFull = errors.New("boundary intent queue is full")

// BoundaryIntentEmitter owns the serialized detector and exposes a bounded,
// non-blocking handoff to the session orchestrator. Observe must not be called
// concurrently; Intents may be consumed concurrently.
type BoundaryIntentEmitter struct {
	detector      *BoundaryDetector
	intents       chan BoundaryIntent
	observer      func(BoundaryIntent)
	continuedFrom time.Time
}

func NewBoundaryIntentEmitter(detector *BoundaryDetector) (*BoundaryIntentEmitter, error) {
	return NewBoundaryIntentEmitterObserved(detector, nil)
}

func NewBoundaryIntentEmitterObserved(detector *BoundaryDetector, observer func(BoundaryIntent)) (*BoundaryIntentEmitter, error) {
	if detector == nil {
		return nil, errors.New("boundary detector is required")
	}
	return &BoundaryIntentEmitter{
		detector: detector,
		intents:  make(chan BoundaryIntent, BoundaryIntentQueueCapacity),
		observer: observer,
	}, nil
}

// HoldUntilRearm makes a replacement source require a retreat from its edge.
func (emitter *BoundaryIntentEmitter) HoldUntilRearm() { emitter.detector.armed = false }

// ResumeContinuousGesture admits the next physical sample through the normal
// detector. The caller owns the same serialization as ObserveHeight.
func (emitter *BoundaryIntentEmitter) ResumeContinuousGesture(start time.Time) {
	emitter.detector.armed = true
	emitter.continuedFrom = start
}

func (emitter *BoundaryIntentEmitter) VerticalBoundary() bool {
	return emitter.detector.config.Edge.Vertical()
}

func (emitter *BoundaryIntentEmitter) Observe(action InputAction, pointerX int32) error {
	return emitter.ObserveHeight(action, pointerX, 0)
}

func (emitter *BoundaryIntentEmitter) ObserveHeight(action InputAction, pointerX int32, height EdgeHeight) error {
	if emitter == nil || emitter.detector == nil || emitter.intents == nil {
		return errors.New("boundary intent emitter is not initialized")
	}
	continuedFrom := emitter.continuedFrom
	intent, fired, err := emitter.detector.observe(action, pointerX, height)
	if !continuedFrom.IsZero() {
		emitter.continuedFrom = time.Time{}
		if !fired {
			emitter.HoldUntilRearm()
		}
	}
	if err != nil || !fired {
		return err
	}
	// Preserve the local monotonic decision time before the consumer can run.
	intent.DecidedAt = time.Now()
	intent.ContinuedFrom = continuedFrom
	select {
	case emitter.intents <- intent:
		if emitter.observer != nil {
			emitter.observer(intent)
		}
		return nil
	default:
		return ErrBoundaryIntentQueueFull
	}
}

func (emitter *BoundaryIntentEmitter) Intents() <-chan BoundaryIntent {
	if emitter == nil {
		return nil
	}
	return emitter.intents
}
