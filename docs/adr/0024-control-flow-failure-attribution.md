# ADR 0024: Attribute failures to handoff stages and session components

- Status: Accepted
- Owner: cherr
- Scope: Phase 0 `agent-session` control flow, supervisor failure attribution and strict checker
- Relationship: ADR replaces `lastFailureComponent` of 0014, and maintains the operation policy of ADR
  0015·0023

## Context

In the 2026-07-17 S-B/S-A v14 execution, the source boundary intent was `22`, the destination entry was
`18`, and the source capture activation was `11`. Users observed that some round trips did not occur
immediately and then resumed. Both supervisors left session failure cases `7` and
`lastFailureComponent=peer-session`, but with these values alone, it was not possible to distinguish
where a generation stopped among boundary admission, request write, remote grant, local grant apply,
source activation, and capture activation.

The existing component value records the boundary observed first among goroutines that terminate
simultaneously. If source activation failure closes the connection, the peer reader also fails, so
subsequent read errors could be seen before the actual source cause. The aggregate difference of `22-18=4`
and `18-11=7` indicates a likely location, but does not prove generational causality.

## Decision

- `krasis.lab.agent-session/v15` adds aggregate `controlFlow` without payload, coordinates, and timestamp.
- `boundary` classifies queued intent into admitted, not-ready drop, and admission failure. The current
  not-ready drop and 32px rearm policies do not change. In the report where the source action was actually
  sent, the sum of the three categories must be exactly the same as the queued intent. Only the
  destination evidence is complete, and reports remaining in the queue just before the opposite boundary
  ends are allowed to remain unclassified according to the existing one-way evidence contract.
- outbound counts request write, grant receive/apply, source session activation, capture activation and
  revoke receive. If the connection is disconnected after writing and before receiving a response, it is
  not assumed to be successful and is classified as `OutcomeUnknown`.
- inbound counts request receive, return arm, grant write, entry commit and revoke write. Commit the entry
  only after the grant write is completed.
- transport counts the number of local connection interrupts and subsequent peer reader awakenings. Errors
  caused by local interrupts are preserved together with read errors caused by connection closing.
- The supervisor records `firstFailure` and `failureCounts` instead of `lastFailureComponent`. Each
  failure has only stable `component`, `phase`, and `code` triples, and the raw error string is not
  included in the report.
- Failure attribution gives priority to the actual typed cause in the following order: source/capture
  activation, outbound state transition, semantic write, local-interrupt read, remote EOF·truncated
  frame·general I/O, heartbeat timeout. The existing runtime component is used as a fallback only when
  there is no corresponding cause.
- The triple of `failureCounts` cannot overlap, the count sum must be exactly equal to
  `supervisor.sessionFailures`, and `firstFailure` must be included in the distribution. The control-flow
  stage total must also match the existing source/destination/capture aggregate.
- If there is even one step failure, the report fails as `control_flow_failure_observed`, and if there is
  a not-ready drop, the report fails as `boundary_not_ready_drop_observed`. If the sum itself is
  contradictory, it is `invalid_control_flow_evidence` or `invalid_failure_evidence`.
- The strict pair checker uses `krasis.lab.agent-session-check/v12`, and the phase 0 aggregate uses
  `krasis.lab.phase0-check/v12`.

## Results

The next two physical device runs can be narrowed down just by reporting which section among
`queued→admitted→request write`, `request receive→grant write→entry commit`, and
`grant receive→apply→source activate→capture activate` the loss or failure occurred. Even if the source
disconnects first, `peer-reader/read/after_local_interrupt` does not cover the original source failure.

This measurement is not a per-generation trace. Because the aggregates of multiple round trips are
combined, a single event cannot be reconstructed by arbitrarily pairing counters from different
generations. Even after the steps are narrowed down as a result of v15, changing the retry, boundary
debounce, rearm distance, or focus policy requires separate ADR and physical device verification.

## Alternatives

- Saving event timeline by session·epoch: Although causality is strong, it is postponed because the scope
  of timestamp and identifier preservation increases and the Phase 0 privacy contract is expanded.
- Only the existing `lastFailureComponent` is maintained: secondary peer read symptoms cover the actual
  source cause, so the cause cannot be separated, so it is dismissed.
- Immediately retry the not-ready boundary: Changing the operation before diagnosis can hide intermittent
  defects and is therefore rejected.
- Raw error string storage: Dismissed because the address, operating status, and internal values may be
  mixed and it is not a stable contract.

## Verification gate

- The unit test verifies the three categories of boundary admission, request/grant/entry order, and local
  interrupt cause preservation.
- The supervisor test verifies whether the source/capture typed cause takes precedence over the subsequent
  peer read error.
- The report test verifies control-flow conservation, `uint64` overflow, failure count sum, and stable
  triple allowlist.
- Actual S-A/S-B execution repeats the intermittent round trip, leaving v15 report and guard on both
  sides. Even if the result is clean, it does not assume that the hardware defect has disappeared, but
  first checks whether boundary drop and stage failure are 0.
