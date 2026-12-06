# ADR 0008: Classify injection failures by certainty of application

- Status: Accepted
- Owner: cherr
- Scope: Windows destination input adapter and Phase 0 crash guard

## Context

Application and crash guard record the token before key-down or button-down. If you treat all adapter
errors as having the same meaning, even inputs that clearly failed before calling `SendInput` will remain
as pressed, creating an unnecessary up, and conversely, if you roll back a partial injection or error with
unknown results, you lose the owner to recover the input that was actually pressed. Since auto-repeat
key-down re-prepares already recorded tokens, there is also the problem of deleting the guard record of
the original down while canceling one failed repetition.

## Decision

- Input adapter errors provide `NOT_APPLIED`, `PARTIALLY_APPLIED`, and `OUTCOME_UNKNOWN` certainty
  separately from success.
- If the return value of `SendInput` is `0`, it is classified as `NOT_APPLIED` in which no requested event
  has been inserted, if it is less than the number of requests but larger than `0`, it is classified as
  `PARTIALLY_APPLIED`, and if the impossible value exceeds the number of requests, it is classified as
  `OUTCOME_UNKNOWN`. Context cancellation before calling is also `NOT_APPLIED`.
- New press journal entries are rolled back only at `NOT_APPLIED`. Repeat press of existing tokens,
  `PARTIALLY_APPLIED`, `OUTCOME_UNKNOWN` and unclassified adapter errors are conservatively maintained.
- `PREPARE_PRESS` ACK of crash guard protocol v2 distinguishes between new token creation and already
  prepared tokens. Remove the guard item as `CANCEL_PRESS` only when the newly prepared press is
  `NOT_APPLIED`.
- Release failures are maintained in the guard and application journal regardless of certainty. Only
  successful ups are removed as `RELEASED`.
- For errors and evidence, only certainty and aggregate event counts are allowed. The token code or actual
  input content is not added to the log or report.

## Results

Canceling before calling or `SendInput` zero result does not leave a ghost press record. Partial injection
and impossible return values maintain the cleanup owner. Repeated down failures do not erase the guard
record of existing held tokens.

This category is software certainty using the `SendInput` return contract. It does not prove problems that
occur after power off, simultaneous termination of guard and agent, and return from within Windows, nor
does it verify the actual operation of UIPI for each device.

## g207: bounded injection and independent cleanup

The serialized runtime gives each admitted input action a two-second context,
matching the protected worker's I/O budget. An earlier session deadline still
wins. Adapters must finish or retire their operation before returning; the
runtime does not detach injection into a goroutine or accept a queued heartbeat
ahead of it. After an expired or canceled injection, key-up recovery gets a fresh
two-second context that retains the original values without its cancellation.
A late successful adapter return still faults the expired operation. Failed
releases retain their ledger and fault state for the existing recovery owner.
No uncertain operation is retried on another backend.

Tests distinguish a stalled adapter from network delivery: a complete input
frame is available before a heartbeat, injection waits until its deadline,
cleanup releases the potentially applied key, and the heartbeat is never
accepted as a liveness receipt. A native call that ignores context cannot be
preempted by this budget; it remains synchronously owned until it returns.
Two-PC input, protected-window reentry and latency still require device checks.

## g208: Admission and release-plan cancellation

The same input budget now starts before the peer write-coordinator gate and
runtime lock. A canceled runtime waiter does not advance the input stream and
still records a rejected disposition. Runtime failure and recovery-state queries
honor the cleanup caller's deadline; an unavailable snapshot is not guessed as
LOCAL. Service-client and protected-lease waiters likewise cancel before sending
input, with elapsed lock waits retained in the existing duration-only profile.

ReleaseAll stops submitting the remaining plan after context expiry. Its report
keeps the existing plan-based Attempted count and conservation with Released and
Remaining. Every unsubmitted or unconfirmed token stays in the pressed ledger.
Ordinary release failures still allow other tokens to be released within the
budget. Tests cover a slow key-up followed by fresh recovery, failed cleanup
followed by a later successful recovery, and cancellation between two releases.
These changes do not preempt a native call that ignores its context or authorize
another backend to replay uncertain input.

## Alternatives

- Maintain journal in all failures: Safe for stuck inputs, but creates unnecessary ups even for certain
  non-injections.
- Rollback on all failures: Partial injections and recovery of actual held inputs with unknown results are
  dismissed due to loss of owner.
- Save repeated presses as separate tokens: Unnecessarily increases the wire and cleanup states and does
  not match the held state of Windows, so it is not adopted.
