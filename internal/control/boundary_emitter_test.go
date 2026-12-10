package control

import (
	"errors"
	"testing"
	"time"
)

func TestBoundaryIntentEmitterHandsOffWithoutBlocking(t *testing.T) {
	emitter, err := NewBoundaryIntentEmitter(newRightBoundaryDetector(t))
	if err != nil {
		t.Fatalf("NewBoundaryIntentEmitter() error = %v", err)
	}
	if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: 1}, 99); err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	select {
	case intent := <-emitter.Intents():
		if intent.DecidedAt.IsZero() || intent.DecidedAt.After(time.Now()) {
			t.Fatal("consumer did not receive the pre-publication decision time")
		}
		if intent.Edge != ScreenEdgeRight || intent.X != 99 {
			t.Fatalf("intent = %+v", intent)
		}
	default:
		t.Fatal("boundary intent was not queued")
	}
}

func TestBoundaryIntentEmitterPreservesQueuedIntentOnOverflow(t *testing.T) {
	detector := newRightBoundaryDetector(t)
	emitter, err := NewBoundaryIntentEmitter(detector)
	if err != nil {
		t.Fatalf("NewBoundaryIntentEmitter() error = %v", err)
	}
	if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: 1}, 99); err != nil {
		t.Fatalf("first Observe() error = %v", err)
	}
	if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: -10}, 89); err != nil {
		t.Fatalf("rearm Observe() error = %v", err)
	}
	err = emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: 10}, 99)
	if !errors.Is(err, ErrBoundaryIntentQueueFull) {
		t.Fatalf("overflow error = %v", err)
	}
	intent := <-emitter.Intents()
	if intent.X != 99 || intent.Edge != ScreenEdgeRight {
		t.Fatalf("preserved intent = %+v", intent)
	}
}

func TestBoundaryIntentEmitterObservesOnlyQueuedIntents(t *testing.T) {
	detector := newRightBoundaryDetector(t)
	observed := 0
	emitter, err := NewBoundaryIntentEmitterObserved(detector, func(BoundaryIntent) { observed++ })
	if err != nil {
		t.Fatalf("NewBoundaryIntentEmitterObserved() error = %v", err)
	}
	if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: 1}, 99); err != nil {
		t.Fatalf("first Observe() error = %v", err)
	}
	if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: -10}, 89); err != nil {
		t.Fatalf("rearm Observe() error = %v", err)
	}
	if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: 10}, 99); !errors.Is(err, ErrBoundaryIntentQueueFull) {
		t.Fatalf("overflow error = %v", err)
	}
	if observed != 1 {
		t.Fatalf("observed queued intents = %d, want 1", observed)
	}
}

func TestBoundaryIntentEmitterValidatesConstruction(t *testing.T) {
	if _, err := NewBoundaryIntentEmitter(nil); err == nil {
		t.Fatal("NewBoundaryIntentEmitter(nil) error = nil")
	}
	var emitter *BoundaryIntentEmitter
	if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: 1}, 1); err == nil {
		t.Fatal("nil Observe() error = nil")
	}
	if emitter.Intents() != nil {
		t.Fatal("nil Intents() returned a channel")
	}
}

func TestReplacementBoundaryRequiresRetreatWithoutContinuedGesture(t *testing.T) {
	detector := newRightBoundaryDetector(t)
	emitter, err := NewBoundaryIntentEmitter(detector)
	if err != nil {
		t.Fatal(err)
	}
	emitter.HoldUntilRearm()
	for range 3 {
		if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: 1}, detector.end); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-emitter.Intents():
		t.Fatal("replacement crossed without a retreat or a proven gesture")
	default:
	}
	if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: -1}, detector.end-detector.config.RearmDistance); err != nil {
		t.Fatal(err)
	}
	if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: 1}, detector.end); err != nil {
		t.Fatal(err)
	}
	select {
	case <-emitter.Intents():
	default:
		t.Fatal("retreat did not rearm the ordinary detector")
	}
}

func TestContinuedBoundaryKeepsOriginalTimingOnlyForOnePush(t *testing.T) {
	detector := newRightBoundaryDetector(t)
	emitter, err := NewBoundaryIntentEmitter(detector)
	if err != nil {
		t.Fatal(err)
	}
	emitter.HoldUntilRearm()
	start := time.Now().Add(-100 * time.Millisecond)
	emitter.ResumeContinuousGesture(start)
	outward := InputAction{Kind: InputPointerMove, DeltaX: 1}
	if err := emitter.Observe(outward, detector.end); err != nil {
		t.Fatal(err)
	}
	select {
	case intent := <-emitter.Intents():
		if !intent.ContinuedFrom.Equal(start) || !intent.DecidedAt.After(start) {
			t.Fatalf("unexpected timestamps: %+v", intent)
		}
	default:
		t.Fatal("confirmed movement did not reach the ordinary boundary")
	}
	if err := emitter.Observe(InputAction{Kind: InputPointerMove, DeltaX: -1}, detector.end-detector.config.RearmDistance); err != nil {
		t.Fatal(err)
	}
	if err := emitter.Observe(outward, detector.end); err != nil {
		t.Fatal(err)
	}
	select {
	case intent := <-emitter.Intents():
		if !intent.ContinuedFrom.IsZero() {
			t.Fatal("later ordinary crossing inherited an expired start")
		}
	default:
		t.Fatal("ordinary crossing did not rearm")
	}
}
