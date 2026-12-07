package agent

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/wininput"
)

const (
	// Optional construction needs room for service authentication and child
	// startup. It must not also determine how long an approved entry waits.
	InputPreparationTimeout   = 750 * time.Millisecond
	InputPreparationEntryWait = 300 * time.Millisecond
	preparationHintLifetime   = 500 * time.Millisecond
	// Keep margin beyond the independent two-second sender/receiver gates.
	// Renewal is driven only by fresh physical movement, never a timer.
	preparationHintRenewal = 2*time.Second + 100*time.Millisecond
)

type inputPreparer interface {
	PrepareInput(context.Context, transport.AuthenticatedPeerContext, time.Time)
}

// Observe runs on serialized physical input threads. Only enqueue a timestamp;
// network I/O and process creation never run under the hook's physical gate.
type preparationBoundary struct {
	next        wininput.BoundaryObserver
	config      control.BoundaryConfig
	hints       chan time.Time
	sent        bool
	sentAt      time.Time
	rearmAt     int64
	sampleX     int32
	sampleAt    time.Time
	band        int64
	movementAt  time.Time
	resumeUntil time.Time
}

func (p *preparationBoundary) Observe(action control.InputAction, x int32) error {
	return p.ObserveHeight(action, x, 0)
}

func (p *preparationBoundary) VerticalBoundary() bool { return p.config.Edge.Vertical() }

func (p *preparationBoundary) ObserveHeight(action control.InputAction, x int32, height control.EdgeHeight) error {
	if err := wininput.ObserveBoundaryHeight(p.next, action, x, height); err != nil {
		return err
	}
	if action.Kind != control.InputPointerMove || !p.config.AllowsEntryHeight(height) {
		return nil
	}
	p.offerPreparation(action, x, time.Now())
	return nil
}

func (p *preparationBoundary) offerPreparation(action control.InputAction, x int32, now time.Time) bool {
	if !p.preview(action, x, now) {
		return false
	}
	select {
	case p.hints <- now:
		p.preparationHintSent(now)
		return true
	default:
		// A full queue has not accepted this renewal. Fresh movement may retry
		// admission without consuming the local cooldown.
		return false
	}
}

func freshPreparationHint(at, now time.Time) bool {
	age := now.Sub(at)
	return !at.IsZero() && age >= 0 && age < preparationHintLifetime
}

func runPreparationSender(ctx context.Context, hints <-chan time.Time, runtime *application.SessionRuntime, coordinator *peer.SessionWriteCoordinator) error {
	var last time.Time
	payload, _ := transport.EncodeControlPayload(transport.ControlCommand{Kind: transport.ControlPrepareInput})
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case at := <-hints:
			now := time.Now()
			if !freshPreparationHint(at, now) || (!last.IsZero() && now.Sub(last) < 2*time.Second) {
				continue
			}
			last = now
			// Queue admission and I/O share the original hint's lifetime.
			// Using the session context for I/O can hold the semantic gate for
			// the full frame timeout after this optional hint is already stale.
			// Expiry before admission is harmless; a started TLS write failure
			// remains fatal because its outcome can be partial/unknown.
			writeCtx, cancel := context.WithDeadline(ctx, at.Add(preparationHintLifetime))
			attempted := false
			err := coordinator.Execute(writeCtx, func(writer peer.FrameWriter) error {
				// Preparation is only a hint. Never hold the network write gate
				// behind an injection/cleanup operation owning the runtime mutex.
				// Actual grants still use the serialized, authenticated runtime.
				if runtime.LeaseWatch().State != control.StateLocal || !freshPreparationHint(at, time.Now()) {
					return nil
				}
				attempted = true
				return writer.WriteFrameContext(writeCtx, transport.Frame{Kind: transport.MessageControl, Payload: payload})
			})
			cancel()
			if err != nil && attempted {
				// Calling the writer does not prove TLS I/O started: its own
				// gate may expire first (including after a scheduling pause).
				// Only its explicit admission receipt establishes zero bytes.
				var failure *transport.FrameWriteFailure
				if errors.As(err, &failure) && failure.Kind == transport.MessageControl && failure.Phase == "admission" &&
					(errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
					continue
				}
				// A frame writer failure may have partially written TLS data.
				// It cannot be treated as a harmless preparation rejection.
				return err
			}
		}
	}
}

func runPreparationReceiver(ctx context.Context, hints <-chan time.Time, runtime *application.SessionRuntime, preparer inputPreparer, authenticated transport.AuthenticatedPeerContext, prepareOnConnect ...bool) error {
	var last time.Time
	prepare := func(at time.Time) {
		now := time.Now()
		if ctx.Err() != nil || preparer == nil || !freshPreparationHint(at, now) || (!last.IsZero() && now.Sub(last) < 2*time.Second) || runtime.LeaseWatch().State != control.StateLocal {
			return
		}
		last = now
		prepareCtx, cancel := context.WithTimeout(ctx, InputPreparationTimeout)
		defer cancel()
		preparer.PrepareInput(prepareCtx, authenticated, now)
	}
	// The negotiated authenticated connection is one bounded demand. Starting
	// before physical approach keeps first entry from racing the initial builder.
	// Use the same fresh policy check, cooldown and timeout as movement hints;
	// this grants no lease and adds no periodic renewal or peer frame.
	if len(prepareOnConnect) > 0 && prepareOnConnect[0] {
		prepare(time.Now())
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case at := <-hints:
			prepare(at)
		}
	}
}
