package peer

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/transport"
)

func heartbeatReadLane(ctx context.Context, runtime *application.SessionRuntime, now ObservationClock, timeout time.Duration, observer LivenessObserver, pressure *inputPressure) func(transport.Frame) (bool, error) {
	return func(frame transport.Frame) (bool, error) {
		// Link checks always stay ordered behind their preceding revoke.
		if len(frame.Payload) >= 3 && frame.Payload[2] != 0 {
			return false, nil
		}
		started := time.Now()
		busy := pressure != nil && transport.TakeInputPressure(frame.Payload)
		sessionID, err := transport.DecodeHeartbeatPayload(frame.Payload)
		if err != nil {
			return false, nil
		} // Ordered dispatch retains malformed-frame recovery.
		gate := time.Now()
		observedAt := now()
		work := time.Now()
		accepted, err := runtime.ObserveHeartbeatAhead(ctx, sessionID, observedAt, timeout)
		if err != nil {
			return false, nil // The ordered owner rechecks deadlines and performs recovery.
		}
		if accepted && pressure != nil {
			pressure.observe(sessionID, busy)
		}
		if accepted && observer != nil {
			completed := time.Now()
			observer.ObserveHeartbeatReceived(sessionID, observedAt)
			if progress, ok := observer.(HeartbeatReceiveObserver); ok {
				progress.ObserveHeartbeatReceive(HeartbeatStart, started)
				progress.ObserveHeartbeatReceive(HeartbeatGate, gate)
				progress.ObserveHeartbeatReceive(HeartbeatWork, work)
				progress.ObserveHeartbeatReceive(HeartbeatComplete, completed)
			}
		}
		return accepted, nil
	}
}
