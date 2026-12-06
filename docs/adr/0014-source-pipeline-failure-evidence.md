# ADR 0014: Count source pipeline stages and attribute session failures

- Status: Accepted
- Owner: cherr
- Scope: Phase 0 `agent-session` report, supervisor and strict checker

Subsequent decisions: classification of queue rejection reasons and correction of return contention are
owned by ADR 0015. In v15's structured failure origin and control-flow stage evidence, ADR 0024 replaces
the `lastFailureComponent` contract.

## Context

The Precision Touchpad wheel of the 2026-07-15 gram13 was observed as the physical wheel 505 in the
independent `capture`, but in two live agent reports, both the source and destination wheels were 0. The
second execution ended with `agent_session_failed` in about 20 seconds out of the 60 second request, and
the HP15 receive gap also increased to 2889ms, just before the 3000ms timeout. The existing
`sourceInput.wheels` counted only actions that succeeded in network writing, so it was not possible to
distinguish whether the wheel disappeared among hook, mapper, queue, or sender. The supervisor also did
not combine all session failures into one and preserve the first failed component.

## Decision

- `krasis.lab.agent-session/v9` adds aggregate `sourcePipeline.wheel`.
- `hookObserved` is the physical wheel hook message number excluding the injected/tagged event.
- `mapped` is the normalized wheel number as non-zero signed vertical/horizontal `InputAction`.
- `queueAccepted` and `queueRejected` are the bounded queue offer results of current source generation.
- `sent` is the number of wheels where ordered transport write was successful and must be the same as the
  existing `sourceInput.wheels`.
- Strict evidence requires `mapped<=hookObserved`, `queueAccepted+queueRejected=mapped`,
  `sent<=queueAccepted`, and `sent=sourceInput.wheels`. Verification is done using a subtractive method to
  avoid overflow.
- `supervisor.lastFailureComponent` records only one of `source-session`, `source-hook`,
  `boundary-orchestrator`, `return-controller`, `peer-session`, `peer-liveness`, and `unknown`.
- Component error wraps the internal cause and preserves it in cleanup judgment, but only the component
  name is projected in the report. Text errors, input delta, coordinates, session/epoch/lease and
  addresses are not recorded.
- `krasis.lab.agent-session-check/v6` and `krasis.lab.phase0-check/v6` strictly verify v9 shape and count
  invariant.

## Results

With the following two machine runs, you can narrow down whether the missing wheel originated in the
mapping, queue offer, sender, or peer component before the hook observation. The measurement observer does
not receive payload, but only counts action kind and success. The source pipeline count itself is not a
product performance SLO and is maintained as regression evidence in the Phase 0 report even after the
cause has been determined.

`lastFailureComponent` is the initial component boundary, not the root cause string. For example, if the
remote closes the connection first, it may appear as `peer-session` locally, so both reports must be
compared together.

## Alternatives

- Raw error string storage: Input values, addresses and operational information may be mixed and it is
  rejected as it is not a stable contract.
- Wheel delta and timestamp storage: Although diagnostic power is high, it exposes usage patterns and is
  therefore rejected as aggregate evidence.
- Add only a separate wheel-only probe: It does not reproduce the live lease, queue, sender, and heartbeat
  interactions, so it can be used as an auxiliary diagnosis, but is rejected as the main evidence for this
  defect.
