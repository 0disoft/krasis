# ADR 0021: Measure wheel input surfaces and forwarding during active sessions

- Status: Accepted
- Owner: cherr
- Scope: Phase 0 Windows source wheel diagnostics and report gate
- Relationship: Maintain the hook-owned wheel payload of ADR 0013 and extend the standalone input surface
  diagnosis of ADR 0019 to the active session.

## Context

In standalone `wheel-surface`, the physical hook wheel and raw input wheel of the same operation section
were observed as `77/77`, respectively, resulting in `HOOK_AND_RAW`. This result refutes the past
hypothesis that there is no wheel flag in Raw Input. However, both values are aggregate counts. Since
the same OS event is not correlated between the hook callback and the raw packet, it cannot be proven that
the two surfaces represent exactly the same event with just the number `77/77`.

`HOOK_AND_RAW` is not the basis for split suppression or send ownership. If Raw Input creates the payload
and the hook changes to only handle suppression, the exact event identity, ordering, and failure handling
between the two asynchronous callbacks must be redefined. The standalone report does not have active
lease, suppression, source queue, or transport send, so its boundaries cannot be verified.

## Decision

- `WH_MOUSE_LL` continues to be the only mapper and sender ingress for the vertical/horizontal wheel
  payload. Raw Input does not create or send wheel payload.
- `sourcePipeline.wheel` of `krasis.lab.agent-session/v12` maintains the existing `hookObserved`,
  `synthesizedObserved`, `mapped`, `queueAccepted`, `queueRejected`, `rejectedInactive`,
  `rejectedInvalid`, `rejectedOverflow`, and `sent`.
- Adds independent aggregate evidence during an active source session to the same object.
  - `rawObserved`: Number of raw vertical/horizontal wheel axis observations that are valid, untagged, and
    have non-zero delta.
  - `activeHookMoves`: physical `WH_MOUSE_LL` move callback number without tag
  - `activeHookButtons`: Number of physical `WH_MOUSE_LL` button callbacks without tag
- The three counters only count the active source session section. Coordinates, delta, timestamp, device
  identity and event trajectory are not stored.
- `rawObserved`, `activeHookMoves`, `activeHookButtons`, `hookObserved` and `synthesizedObserved` are
  independent aggregates. It does not require exact equality between counters or correlation of one OS
  event, and does not imply suppression of raw input or payload ownership.
- In the report, if it is `rawObserved>0` but `sent==0`, `passed=false` and stable failure code
  `raw_wheel_observed_without_forwarding` are left. The strict checker also fails the file with the same
  code.
- The strict checker schema is `krasis.lab.agent-session-check/v9`, the phase 0 aggregate schema is
  `krasis.lab.phase0-check/v9`.

## Results

The next two device executions determine whether “the raw wheel was not in the OS” and “is it missing from
the active hook or forwarding path” in one report. If it is `rawObserved>0`, `activeHookMoves>0` or
`activeHookButtons>0` and the wheel is `hookObserved=0`, the active low-level hook is alive and a mouse
callback is received, but only the wheel callback is not visible. `rawObserved>0` and `sent=0` are not
owner transition signals, but are safe stop gates that reproduce the current hook-owned forwarding
failure.

This measurement alone does not prove whether Raw/hook is duplicated, in order, or has the same event, or
whether it is singlely applied per notch of a general mouse. Payload ownership changes are not allowed
without a new ADR with separate event correlation and suppression/send failure contract.

Since Raw Input is an asynchronous queue, `rawObserved` is counted based on the active source session at
the time of dequeue, not at the time of packet generation. If late packets from the previous LOCAL or
INBOUND section are processed after the next outbound activation, a conservative false failure may occur.
This diagnostic report does not overestimate safety success, but should rule out the possibility of a
backlog immediately after conversion before determining the cause of failure.

## Alternatives

- Immediate transfer of wheel payload ownership to Raw Input: Dismissed because standalone `HOOK_AND_RAW`
  does not verify active suppression, queue and send boundaries.
- Separate hook suppression and raw send and dedupe with aggregate count: Since there is no same OS event
  identity, omission and duplication cannot be distinguished, so it is rejected.
- Maintain only the existing hook counter: While the raw wheel is observed, failures with hook-owned
  forwarding of 0 are rejected because they cannot be directly distinguished from the active session.

## Verification gate

- Collect gram13 Precision Touchpad and regular mouse each into a new `agent-session/v12` report.
- After crossing the boundary, move the pointer, leave active hook health, wait 1 second, and then
  operate the wheel.
- In the active section, `rawObserved`, `activeHookMoves`, `activeHookButtons`, existing wheel pipeline
  and destination wheel are compared together.
- Check if `rawObserved>0 && sent==0` report fails as `raw_wheel_observed_without_forwarding`.
- A regular mouse separately manually verifies that a notch is applied to the destination only once.
