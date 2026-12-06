# ADR 0015: Apply return hysteresis and isolate retired source generations

- Status: Accepted
- Owner: cherr
- Scope: Windows destination return boundary, source queue generation and Phase 0 evidence

Subsequent decision: The exact input drain remaining in the opposite direction transport after local
return is owned by ADR 0016.

## Context

In the experiment of transferring touchpad control from 2026-07-15 gram13 to HP15, pointer 1861 times and
button down/up times were transmitted 14 times, but physical wheel 124 times were all rejected in the
source queue. The gram13 report was `hookObserved=124`, `mapped=124`, `queueAccepted=0`,
`queueRejected=124`, and `sent=0`, and HP15 was injected 1638 times for pointer and 14 times for button
down/up, but the wheel was injected 0 times. Both devices reacquired the connection 6 times for 2 minutes
and recorded the last failure component as `peer-session`.

The destination cursor is placed inside 1px at the border opposite the source edge, but the existing
return detector was armed at the same time as entry. Immediately after entry, if the remaining relative
movement is outside, it can be revoked immediately, and the user manipulates the local wheel of the source
while looking at the inactive cursor remaining at the destination. Additionally, if the revoke overlaps
with an already dequeued send in the source queue, a send error in the discarded generation could cause
the entire worker to fail, closing the TCP session even after a normal return, and causing a supervisor
reconnect.

## Decision

- The destination return detector is not return-ready immediately after entry.
- The source `RIGHT` entry becomes return-ready only after one observation of moving inward from the left
  border of the destination, and the source `LEFT` entry moving inward from the right border of the
  destination by more than the configured rearm distance.
- After it becomes return-ready, the exact entry edge must be reached again to issue a return intent.
- `--rearm-distance` applies the same value to source boundary rearmament and destination return
  hysteresis.
- The configured distance must be larger than the cursor entry inset and smaller than the current single
  screen width. If it exceeds the screen width, destination return-ready will be false forever, so it is
  rejected before the hook starts.
- The rearm of an exact intent whose revoke was rejected due to input being held remains in the already
  satisfied return-ready state.
- If the generation is discarded after the source sender dequeues its action, and the send fails, the
  error does not cause the current generation to fail. New generation actions continue to be sent by the
  same worker.
- In case of send failure and queue overflow of the current generation, suppression is immediately
  canceled as before and the session is terminated as fail-closed.
- `krasis.lab.agent-session/v10` classifies wheel queue rejection as `rejectedInactive`,
  `rejectedInvalid`, and `rejectedOverflow`. The sum of the three values must equal `queueRejected`.
- The strict checker schema is `krasis.lab.agent-session-check/v7`, the phase 0 aggregate is
  `krasis.lab.phase0-check/v7`.

## Results

It prevents control from being returned due to residual delta immediately after entry, and contention
between normal returns and in-flight sends does not unnecessarily disconnect long-term peer connections.
The user can return to the boundary in the source direction only after moving inward from the destination
to the rearm distance. 32px Phase 0 The default value requires a small additional movement for the
intended return, but stable control takes precedence over 1px wobble.

It is still necessary to retest both devices to confirm whether the actual gram13 Precision Touchpad is
`queueAccepted>0`, `sent>0` in v10 and `destinationInput.wheels>0` in HP15, or `supervisor.activeCount=1`
and `sessionFailures=0` on both sides.

## Alternatives

- Keep the inactive wheel until the next lease: Dismissed because stale input can be passed to another
  session.
- The inactive wheel is also always suppressed in the source: it is dismissed as a fail-closed UX that
  loses scroll even though it is local control.
- Only the cursor entry inset is greatly increased: The initial position is changed, but it does not solve
  the return detector and generation race, so it is left only as an auxiliary adjustment.
