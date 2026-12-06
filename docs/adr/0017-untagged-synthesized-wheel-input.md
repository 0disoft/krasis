# ADR 0017: Accept untagged Windows-synthesized wheel events as source input

- Status: Accepted
- Owner: cherr
- Scope: Windows `WH_MOUSE_LL` wheel classification and Phase 0 source pipeline evidence
- Substitution relationship: replaces all `LLMHF_INJECTED` wheel exclusion decisions in ADR 0013 and the
  hook observation aggregation in ADR 0014

## Context

In the v10 re-test, which transferred control from 2026-07-15 gram13 to HP15, the pointer 782 times and
button down/up times each 9 times were exactly matched in both reports, and the long-term connection was
also stabilized with HP15's `supervisor.activeCount=1` and `sessionFailures=0`. However, gram13's
Precision Touchpad two-finger scroll was applied to the gram13 local screen, and `hookObserved`, `mapped`,
queue and `sent` of `sourcePipeline.wheel` were all 0.

`LLMHF_INJECTED` in Windows `MSLLHOOKSTRUCT.flags` only indicates which process synthesized the event and
is not the identity of the event injected by Krasis. Krasis' `SendInput` already uses a separate
`dwExtraInfo` tag. If the two signals are treated as the same, even the wheel synthesized by Windows or
the touchpad stack is discarded at the source callback entrance.

## Decision

- Wheels with the Krasis `dwExtraInfo` tag and self-test tag continue to be excluded from remote
  transmission and suppression.
- The vertical/horizontal wheel with no tag and only `LLMHF_INJECTED` set is normalized to the source
  input.
- The local wheel is suppressed only if the action is in the bounded queue of the current outbound
  generation. Inactive, invalid, or overflow rejection maintains existing fail-open·fault boundaries.
- The synthetic wheel observation number without tag is `synthesizedObserved`, which is separated from the
  physical `hookObserved`.
- The strict invariant of `krasis.lab.agent-session/v11` checks `mapped<=hookObserved+synthesizedObserved`
  without overflow. The remaining queue rejection and transport `sent` total contracts are maintained.
- The strict checker is raised to `krasis.lab.agent-session-check/v8`, and the phase 0 aggregate is raised
  to `krasis.lab.phase0-check/v8`.
- The generic low-level hook suppression of pointers and buttons still excludes all injected events. This
  change only applies to hook-owned wheel paths.

## Results

The remote Krasis wheel can be passed as a tagless wheel synthesized by the Precision Touchpad driver or
Windows, leaving it out of the feedback loop with a stable tag. Since untagged wheels created by other
automation programs can be transferred remotely during active lease, input sharing programs such as
Deskflow must be continuously terminated in equipment experiments. The report does not store payload,
delta, coordinates, or producer identity, but only leaves an aggregate count for each source type.

In the next actual gram13 experiment, `synthesizedObserved>0`, `mapped=queueAccepted=sent>0`,
`destinationInput.wheels>0` of HP15, and non-occurrence of gram13 local scroll should be checked together.
For general mouse wheels, check separately `hookObserved>0` and `synthesizedObserved=0` for single
application per notch.

## Alternatives

- Except all `LLMHF_INJECTED` retains: Describes actual local scroll and zero pipeline evidence, but
  leaves defects intact and is dismissed.
- Return to Raw Input wheel: Dismissed due to existing experiments missing the same gram13 Precision
  Touchpad from the Raw Input source.
- The allowlist: low-level hook structure that identifies the producer process is rejected because it does
  not provide stable producer identity.
