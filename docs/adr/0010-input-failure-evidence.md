# ADR 0010: Record aggregate evidence for input failures and cursor rollback

- Status: Accepted
- Decision date: 2026-07-14
- Scope: Phase 0 `agent-session` report and strict checker

## Context

The existing report only recorded the number of successful destination entries. Even if `SendInput`
failure ended the session, the certainty of failure was not left in the report, and the checker could not
distinguish whether the cursor rollback was actually restored after the grant failure, whether it was not
restored to protect the latest physical movement, or whether the rollback itself failed. If you only look
at the number of successes, you may misjudge a safety cleanup failure as a normal experiment.

## Decision

- `krasis.lab.agent-session/v7` records destination input failures only as the cumulative number of
  `NOT_APPLIED`, `PARTIALLY_APPLIED`, `OUTCOME_UNKNOWN`, and unclassified.
- Cursor rollback is recorded as the cumulative number of attempts, restorations, non-restores, and
  failures. If there is no pending entry or the current cursor has already moved after the entry, it is
  safe to not restore. Errors in location confirmation, restoration, and verification are failures.
- All rollback attempts must be accurately classified as restored, unrestored, or failed. If the total
  does not match, it is evidence that the report itself is incorrect.
- If there is any input injection failure or cursor rollback failure, `agent-session` cannot become
  `passed=true`. A safe non-restore or a successful restore does not prevent subsequent authentication
  sessions and destination inputs from passing as long as there is sufficient evidence.
- The file result of `krasis.lab.agent-session-check/v4` contains the original aggregate
  `destinationInput`, and the strict checker verifies the failed aggregate and rollback aggregate again.
- `krasis.lab.phase0-check/v4` contains v4 pair checker results.
- Do not add token code, pointer coordinates/delta, session/epoch/lease, address, certificate, or user
  identifier to the report.

## Results

With just a single report and pair checker, you can confirm that there was no input failure and that the
cursor compensation was sorted. The shape introduced by this decision was later expanded into the
separation of ADR 0012, v8/v5 source/destination. The fact that the tally is 0 does not prove that actual
Windows accurately reported the failure, so zero·partial·unknown injection and physical cursor contention
are verified separately with actual two-device failure-injection.

## Alternatives

- Save runtime error string: Input values and environment information may be mixed and it is not a stable
  contract, so it is rejected.
- Failure record by token: This is convenient for recovery analysis, but is rejected because it exposes
  the key code and input sequence.
- Only rollback failures are recorded: Dismissed because it cannot distinguish between normal failures due
  to the latest physical movement protection and actual failures.
