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
	returns ...*peer.ReturnController,
) error {
	if err := policy.Validate(); err != nil {
		return err
	}
	ticker := time.NewTicker(policy.HeartbeatInterval)
	defer ticker.Stop()
	return runLivenessTicks(ctx, coordinator, runtime, policy, now, observer, ticker.C, ticker.Reset, returns...)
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
	returns ...*peer.ReturnController,
) error {
	if ctx == nil || coordinator == nil || runtime == nil || now == nil || ticks == nil {
		return errors.New("liveness context, coordinator, runtime, observation clock, and ticks are required")
	}
	if err := policy.Validate(); err != nil {
		return err
	}
	timing, _ := observer.(peer.TimerObserver)
	progress, _ := observer.(peer.HeartbeatSendObserver)
	var trend linkTrend
	var reply, timeout <-chan time.Time
	var deadline time.Time
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	step := policy.HeartbeatInterval
	adaptive := len(returns) > 0 && returns[0] != nil && coordinator.SupportsLinkCheck() && policy.PeerTimeout/step >= 6
	cadence := step
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case at := <-reply:
			if !at.Before(deadline) {
				return peer.ErrPeerLivenessExpired
			}
			timer.Stop()
			reply, timeout = nil, nil
		case <-timeout:
			select {
			case at := <-reply:
				if !at.Before(deadline) {
					return peer.ErrPeerLivenessExpired
				}
				reply, timeout = nil, nil
			default:
				return peer.ErrPeerLivenessExpired
			}
		case scheduled, ok := <-ticks:
			if !ok {
				return errors.New("liveness ticker stopped unexpectedly")
			}
			late := max(0, time.Since(scheduled))
			if timing != nil {
				timing.ObserveTimerLateness(late)
			}
			if adaptive && reply == nil {
				w := runtime.LeaseWatch()
				if trend.sample(w, time.Now(), late, policy) {
					bounded, cancel := context.WithDeadline(ctx, w.Progress.Add(policy.PeerTimeout))
					ch, err := returns[0].CheckSilentInbound(bounded, w)
					cancel()
					if err != nil {
						return errors.Join(peer.ErrPeerLivenessExpired, err)
					}
					if ch != nil {
						reply = ch
						deadline = time.Now().Add(2 * step)
						timer = time.NewTimer(time.Until(deadline))
						timeout = timer.C
						trend = linkTrend{}
					}
				}
			}
			pulse, err := peer.PulseLivenessObserved(ctx, coordinator, runtime, now, policy.PeerTimeout, progress)
			if err != nil {
				return err
			}
			// A slow gate or write can leave an overdue ticker event. Rebase
			// only after a successful delayed send. Never delay the first pulse
			// after an inactive lease or reschedule the independent watchdog.
			next := step
			if adaptive && pulse.Sent && (trend.phase == linkConfirming || trend.phase == linkDelayed && trend.slow > 0) && step >= 2*time.Millisecond {
				next = step / 2
			}
			if reset != nil && (next != cadence || pulse.Sent && time.Since(scheduled) >= cadence/2) {
				cadence = next
				reset(next)
			}
			if pulse.Sent && observer != nil {
				observer.ObserveHeartbeatSent(pulse.SessionID, pulse.ObservedAt)
			}
		}
	}
}
