# ADR 0031: Separate dispatch, queue, and destination evidence for input latency and disconnects

- Status: Experimental
- Owner: cherr
- Scope: peer frame dispatch, source input queue, destination input disposition, Phase 0 report
- Relationship: ADR 0030's degraded focus release policy is maintained. It does not determine pointer
  coalescing or transport replacement.

## Context

In 2026-07-18 v20 r2 practical execution, gram13 completed all approved boundary handoffs `46` from
request to revoke. Exact focus restore failed `14` times, but post-hide foreground was classified as
unavailable `14` times, and the session was maintained without capture retention. In other words, the
terminal condition reduction of ADR 0030 worked as intended.

Both supervisors activated the connection eight times over about `2m`. gram13 recorded
`peer-reader/read/remote_eof` all eight times, and HP15 recorded `peer-session/runtime/component_failed`
in seven cases. The maximum heartbeat receive gaps were `753ms` and `850ms`, respectively, both below the
`3s` timeout. HP15 applied `3851` pointer events, `127` wheel events, and `4` button events without error.
The gram13 source reported successfully sending `4358` pointer events, `127` wheel events, and `4` button
events. Wheel and button counts matched. Only the pointer count differed, by `507` events.

This difference may be a frame that arrives late after return and is normally discarded in the retired
stream, or it may be a source queue backlog, destination rejection, or frame dispatch failure. If you only
look at the current counter and merge pointers or change TCP, you can optimize the cause by hiding it.

## Decision

- If the peer reader fails to process a frame after reading it, a stable sentinel for each frame type is
  preserved.
  - `peer-dispatch/control/failed`
  - `peer-dispatch/input/failed`
  - `peer-dispatch/heartbeat/failed`
- Existing more specific failure causes, especially heartbeat timeout and source capture failure, take
  precedence over the above generic dispatch classification.
- The source non-blocking queue leaves the next aggregate-only counter.
  - `enqueued`, `dequeued`, `discardedStale`, `maxDepth`
  - `residenceSamples`, `maxResidenceMicros`
- Counter update of source hook and destination input uses only atomic operations. The report mutex is not
  captured on the hot path. The cost of reading the clock once when offering a source for queue residence
  is specified as the v21 diagnosis cost.
- The destination runtime records `received` once for each input frame and leaves exactly one disposition.
  - `applied`: Applied to actual input port
  - `retiredDrained`: Verified as an ordered late frame of the same retired stream after local return, but
    not applied
  - `rejected`: Stream, action, ordering or injection processing failed
- destination `applied` must be equal to the sum of action `destinationInput`. The disposition sum must be
  equal to `received`. The acceptance report, `rejected>0`, is a failure.
- The source action sum cannot be greater than `dequeued-discardedStale`. Queue residence is not a
  monotonic aggregate, but a duration sample of the process clock, and negative numbers are clamped to
  `0`.
- Coordinates, key code, sequence, session ID, epoch, HWND and raw error string are not included in the
  report.
- Pointer coalescing, queue capacity expansion, transport separation, or reconnection policy changes will
  not be made before the v21 practical results.

## Contract

- agent report: `krasis.lab.agent-session/v21`
- strict pair checker: `krasis.lab.agent-session-check/v18`
- Phase 0 aggregate: `krasis.lab.phase0-check/v17`

The checker verifies source queue conservation and destination disposition conservation. Since there may
still be items waiting in the source queue at the moment the report ends, `enqueued==dequeued` is not
forced. Instead, it asks for `dequeued<=enqueued`, `discardedStale<=dequeued`, and
`residenceSamples==dequeued`.

## Results

In the next practical execution, you can determine whether the perceived slow motion appears as a large
`maxDepth` or `maxResidenceMicros` in the source queue, whether the difference between source transmission
and destination application is accurately explained by `retiredDrained`, and which dispatch kind the
connection termination begins with. If the numbers are normal, you should again suspect Windows pointer
capture or the screen boundary model, not performance estimates.

## Alternatives

- Immediate coalescing of pointer moves: It may feel better, but it eliminates evidence to distinguish
  between loss and normal late drain, so hold off.
- Expansion of queue capacity: Backlog can be held longer without reducing delay.
- All EOFs are treated as normal reconnects: they are rejected as they hide the actual dispatch defect.
- Saving coordinates and sequence trace: Diagnosis becomes easier, but input personal information and
  report sensitivity increase, so it is rejected.

## Verification gate

- The unit test must classify applied, retired-drained, and rejected separately and verify the total
  conservation.
- The source queue test must verify the enqueue/dequeue/depth/residence of the accepted item and the stale
  discard of the revoked generation.
- A malformed control/input frame must preserve both the original decode sentinel and the frame-kind
  dispatch sentinel.
- In gram13/HP15, perform a round trip without menu and drag at least `20` times and save both v21
  reports.
- Compare source `maxDepth`, `maxResidenceMicros`, `discardedStale`, destination `retiredDrained`,
  `rejected`, and supervisor failure distribution, including the rounds where slow motion was felt.
