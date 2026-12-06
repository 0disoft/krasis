# ADR 0012: Report input sent and received separately on each device

- Status: Accepted
- Owner: cherr
- Scope: Phase 0 `agent-session` report and strict pair checker
- Follow-up decision: source pipeline diagnosis shape expands v9/v6 contract of ADR 0014

## Context

`agent-session/v7` could become `passed=true` only when each device received destination input. Therefore,
in a normal experiment in which only one direction was performed, even though the source device crossed
the boundary and successfully transmitted the input, it failed due to `destinationInput=0`. In the
experiment of controlling S-A with a touchpad from 2026-07-15 S-B, 10 entries and pointer movements 1794
times were recorded in S-A, but the source-only S-B report failed with `no_destination_input_observed`.
This is not an input path failure, but a two-way assumption of the evidence model.

## Decision

- `krasis.lab.agent-session/v8` adds aggregate `sourceInput`.
- `sourceInput` records only the number of boundary intents actually entered into the bounded queue and
  the number of successful transport writes, key/button down/up, pointer move, and wheel.
- Even if the boundary detector creates an intent, it does not count intents that are discarded because
  the handoff queue is full. Source actions are also counted only after frame write is successful.
- A single report may pass if it meets the liveness and safety conditions and has either complete source
  evidence or complete destination evidence.
- Source evidence is one or more boundary intents and one or more successfully transmitted actions.
  Destination evidence is one or more entries, return arms, and successfully applied actions.
- `krasis.lab.agent-session-check/v5` checks whether the two reports are individually valid and then
  checks whether the source evidence and destination evidence each exist at least once in the entire pair.
- Exact action count matching between source and destination is not required. The delivery path may be
  normal even if both aggregations are different due to session boundaries and return and cancellation
  points.
- `krasis.lab.phase0-check/v5` contains v5 pair checker results.
- The source evidence does not record key/button code, pointer coordinates/delta, session/epoch/lease, or
  device identifier.

## Results

Even an actual two-equipment experiment performed in only one direction can be judged normal by combining
the source report and destination report. `sourceInput.boundaryIntents` feels like it has not reached the
end of the screen, but it becomes the minimum aggregate data that can be compared to the number of entries
in the next experiment. However, since it is not possible to determine whether the detector fired too
early just by looking at the number of intents, a separate bounded shadow diagnosis is used instead of
storing coordinates or raw packets.

v7/v4 report is not automatically promoted to strict v8/v5 checker input. Existing reports are preserved
as original evidence of the execution at the time, and when new verdicts are needed, they are collected
again as a new executable in the same build.

## Alternatives

- Specially ignore `destinationInput=0` of the source device: Even an empty session that has not been
  transmitted can pass, so it is rejected.
- Both directions must be performed in one run: It is useful for usability verification, but it is not a
  necessary condition for the checker because even normal one-way evidence is discarded depending on the
  end point and human operation sequence.
- Source action payload or coordinate storage: Makes early boundary diagnosis easier, but is rejected in
  aggregate reports because it exposes input content and usage patterns.
