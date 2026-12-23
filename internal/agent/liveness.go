package agent

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/peer"
)

type LivenessPolicy struct {
	HeartbeatInterval time.Duration
	PeerTimeout       time.Duration
}

func (policy LivenessPolicy) Validate() error {
	if policy.HeartbeatInterval <= 0 || policy.PeerTimeout <= policy.HeartbeatInterval {
		return errors.New("heartbeat interval must be positive and peer timeout must be longer")
	}
	return nil
}

func runLiveness(
	ctx context.Context,
	coordinator *peer.SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	policy LivenessPolicy,
	now peer.ObservationClock,
	observer peer.LivenessObserver,
) error {
	if err := policy.Validate(); err != nil {
		return err
	}
	ticker := time.NewTicker(policy.HeartbeatInterval)
	defer ticker.Stop()
	return runLivenessTicks(ctx, coordinator, runtime, policy, now, observer, ticker.C, ticker.Reset)
}

func runLivenessTicks(
	ctx context.Context,
	coordinator *peer.SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	policy LivenessPolicy,
	now peer.ObservationClock,
	observer peer.LivenessObserver,
	ticks <-chan time.Time,
	reset func(time.Duration),
) error {
	if ctx == nil || coordinator == nil || runtime == nil || now == nil || ticks == nil {
		return errors.New("liveness context, coordinator, runtime, observation clock, and ticks are required")
	}
	if err := policy.Validate(); err != nil {
		return err
	}
	timing, _ := observer.(peer.TimerObserver)
	progress, _ := observer.(peer.HeartbeatSendObserver)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case scheduled, ok := <-ticks:
			if !ok {
				return errors.New("liveness ticker stopped unexpectedly")
			}
			if timing != nil {
				timing.ObserveTimerLateness(max(0, time.Since(scheduled)))
			}
			pulse, err := peer.PulseLivenessObserved(ctx, coordinator, runtime, now, policy.PeerTimeout, progress)
			if err != nil {
				return err
			}
			// A slow gate or write can leave an overdue ticker event. Rebase
			// only after a successful delayed send. Never delay the first pulse
			// after an inactive lease or reschedule the independent watchdog.
			if pulse.Sent && reset != nil && time.Since(scheduled) >= policy.HeartbeatInterval/2 {
				reset(policy.HeartbeatInterval)
			}
			if pulse.Sent && observer != nil {
				observer.ObserveHeartbeatSent(pulse.SessionID, pulse.ObservedAt)
			}
		}
	}
}
