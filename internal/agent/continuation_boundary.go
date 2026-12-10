package agent

import (
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/wininput"
)

type continuationBoundary struct {
	emitter *control.BoundaryIntentEmitter
	gesture *wininput.BoundaryContinuation
	config  control.BoundaryConfig
	runtime *application.SessionRuntime
	ready   atomic.Bool
}

func (b *continuationBoundary) VerticalBoundary() bool { return b.config.Edge.Vertical() }

func (b *continuationBoundary) Observe(action control.InputAction, normal int32) error {
	return b.ObserveHeight(action, normal, 0)
}

func (b *continuationBoundary) ObserveHeight(action control.InputAction, normal int32, height control.EdgeHeight) error {
	if b.gesture != nil && b.ready.Load() && action.Kind == control.InputPointerMove {
		gesture := b.gesture
		b.gesture = nil
		if b.runtime.LeaseWatch().State == control.StateLocal && gesture.Confirm(b.config, time.Now(), action, normal, height) {
			b.emitter.ResumeContinuousGesture(gesture.StartedAt())
		}
	}
	return b.emitter.ObserveHeight(action, normal, height)
}
