# ADR 0028: Use a bounded thread-input fallback only when foreground activation is rejected

- Status: Experimental
- Owner: cherr
- Scope: Windows source capture foreground activation and Phase 0 evidence
- Relationship: Maintain the general activation path of ADR 0023, but replace the full rejection of
  `AttachThreadInput` with only a narrow fallback. The two-phase entry and abort rollback of ADR 0027
  remain the same. The deactivation focus restoration fallback is owned by ADR 0029.

## Context

In the 2026-07-18 physical run on gram13, `agent-session/v17` completed boundary requests, grant
application, and source session activation `8/8` times, but activated capture only `2/8` times. The other
`6` attempts were all `captureActivationApiRejected`. Setup failures and lost verifications were both `0`.
The source applied `LeaseCommit` only for the two successful entries and `LeaseAbort` for the six
failures. HP15 recorded `2` commits, `6/6` aborts and entry rollbacks, and `6/6` successful rollbacks.
Two-phase entry prevented half-entry, but Windows foreground policy rejected too many normal repeated
handoffs.

If you unconditionally repeat `SetForegroundWindow` or force user input, there is a risk of foreground
hijacking and local interaction destruction. Conversely, if the first rejection is terminated, the usable
round-trip ratio in gram13 is low. `AttachThreadInput` on Windows can briefly combine the input queues of
two GUI threads to allow foreground transitions, but leaving or repeating the combination can pollute
focus, capture, and keyboard state together.

## Decision

- The existing `SetForegroundWindow` and immediate `GetForegroundWindow` verification are always used as
  the first path. If the normal path succeeds, the thread input queue is not joined.
- Fallback is attempted once only if the first call is rejected by the API or capture window ownership is
  not confirmed immediately after the call.
- The fallback identifies the fixed OS thread that owns the capture window and the foreground window
  thread at that moment. If there is no handle or thread ID or the two threads are the same, fail-closed.
- If `AttachThreadInput(TRUE)` is successful, `SetForegroundWindow` is retried exactly once and the actual
  foreground owner is immediately verified. Regardless of success or failure, `AttachThreadInput(FALSE)`
  must be called.
- If any of attach, detach, retry API or re-verification fails, capture activation does not succeed. The
  source uses `LeaseAbort` and the destination rolls back the prepared entry and cursor. There is no retry
  loop.
- A detach failure is a terminal source-capture failure. Terminates the capture thread, causing Windows to
  discard any remaining queue attachments upon termination of the thread, and do not reuse them in the
  same process.
- The report does not store HWND, thread ID, window title, or process information. Only the aggregate
  outcome remains.

## Evidence contract

`sourcePipeline.wheel` of `krasis.lab.agent-session/v18` adds the following counter.

- `foregroundFallbackAttempted`
- `foregroundFallbackSucceeded`
- `foregroundFallbackAttachFailed`
- `foregroundFallbackDetachFailed`
- `foregroundFallbackApiRejected`
- `foregroundFallbackVerificationLost`

The sum of the five outcomes must be exactly equal to the attempted. Fallback success cannot be greater
than successful capture activation, and the sum of fallback failures cannot be greater than capture
activation failure. supervisor failure triple classifies attach and detach failures as
`source-capture/capture-activate/thread_attach_failed` and
`source-capture/capture-activate/thread_detach_failed`, respectively. In the existing setup, API rejection
and verification loss classification are also not crushed by raw source-hook failure.

The strict pair checker is `krasis.lab.agent-session-check/v15`, the phase 0 aggregate is
`krasis.lab.phase0-check/v15`.

## Results

Normal foreground transitions do not add any new risks. Only rejected executions use a short queue
attachment, and a two-phase commit is performed only when success is confirmed. Failure leaves evidence
for each cause without passing the remote cursor first.

This decision has not yet been verified on the actual gram13/HP15 desktop. The hosted test only proves the
API call sequence, single retry, always detach, failure rollback and counter preservation. You need to
check with the new v18 artifact whether the Windows foreground policy allows fallback in practice and
whether there are focus/capture side effects.

## Alternatives

- Terminate after the first failure: It is safe, but in v17, 6 out of 8 times were rejected, so
  repeatability was lacking.
- Repeat only `SetForegroundWindow` several times: The user foreground is repeatedly hijacked and the
  success conditions are not clear, so it is dismissed.
- `AllowSetForegroundWindow` or separate foreground broker: The scope is larger than the current Phase 0
  as it requires cooperation with the other process or additional authority boundaries, so it is on hold.
- Force disabling local application capture or menu: It destroys the user's drag and state, so it is
  continuously prohibited.
- Maintain attach state during session: Dismissed because the combined range of two thread input queues is
  too large.

## Verification gate

- Menu, drag, pressed input and move/size must continue to be blocked before request in existing local
  admissions.
- Normal activation should not increase fallback attempts.
- After the first foreground rejection, a successful fallback should leave attempted/succeeded `1/1`,
  capture activation, and commit `1`.
- Attach, detach, retry API and verification failures must end with abort and destination rollback,
  leaving the correct aggregate and failure triple, respectively.
- In gram13, repeated round trips without menu and drag should be completed more stably than in v17's
  `2/8`.
- After the round trip, gram13's original application focus should be restored or safely classified as
  skipped, and no capture window should remain.
- touchpad vertical/horizontal wheel, click, drag and keyboard should work on HP15 and no wheel should be
  left in gram13 local application.
- After forced shutdown and peer disconnect, input queue attachment, capture window, touchpad registration
  and suppression should not remain.

## References

- [AttachThreadInput](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-attachthreadinput)
- [SetForegroundWindow](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setforegroundwindow)
