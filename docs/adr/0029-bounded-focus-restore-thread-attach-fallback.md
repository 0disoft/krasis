# ADR 0029: Use a bounded thread-input fallback to restore source focus

- Status: Experimental
- Owner: cherr
- Scope: Windows source capture deactivation, focus restoration and Phase 0 evidence
- Relationship: ADR 0028's foreground activation fallback is symmetrically applied to source focus
  restoration. The two-phase entry and local interaction admission of ADR 0027 are maintained.

ADR 0030 narrows down the terminal policy of accurate focus restoration failure based on v19 practical
results. The bounded fallback itself and the terminal policy of detach failure are maintained.

## Context

2026-07-18 gram13's `agent-session/v18` r3 actual execution approved `10` among the boundary intent `12`
cases, and captured activation and commit `10/10` were completed. Even `9`, where the first foreground
activation was rejected, was successful with ADR 0028 fallback. HP15 left an entry and return arm of
`10/10` and a revoke of `10`.

However, the results of restoring the saved foreground application of gram13 in capture deactivation were
success `1`, failure `9`, and all failures were `focusRestoreApiRejected`. Each failure ended the source
hook, and gram13 recorded `source-hook/runtime/component_failed` and local connection interrupts `9`, and
HP15 recorded `peer-reader/read/remote_eof` and `9` interrupts. During the reconnection gap, the
additional boundary intent `2` became `droppedNotReady`, causing the user to experience intermittent round
trip failures. The maximum receive gap was `522ms`, which was smaller than the `3s` timeout, and there was
no entry, injection, or guard failure, so the first divergence was not a network or destination input
failure, but source focus restoration.

Ignoring the restoration failure hides the capture window, prevents the keyboard focus owner from being
identified, and disguises an actual focus fault as a success. Conversely, if you keep all API rejections
as a terminal, the connection will be re-created after each entry fallback that has already succeeded.

## Decision

- Deactivation attempts restoration only when the capture window is still in the foreground after
  canceling touchpad registration and the saved focus HWND is valid. If this condition is not met, it is
  classified as skipped as before.
- Always use the existing `SetForegroundWindow` and immediate verification for the saved focus HWND as the
  first path.
- The focus restore fallback is only attempted once if the first call is rejected by the API or the HWND
  saved immediately after the call is not confirmed as the foreground.
- The fallback briefly combines the fixed OS thread that owns the capture window and the GUI thread of the
  saved focus HWND as `AttachThreadInput(TRUE)`. Same thread, HWND disappeared, thread lookup failure and
  attach failure are fail-closed.
- After combining, retry `SetForegroundWindow(savedFocus)` exactly once and check the actual foreground
  owner. Regardless of success or failure, `AttachThreadInput(FALSE)` must be called. There is no retry
  loop.
- If the fallback is successful, the final focus result is restored and the source session does not fail.
- Attach, detach, retry API or verification failure is a terminal source-capture failure as before. The
  capture window is hidden and the remaining queue attachments are discarded when the capture thread ends.
- HWND, thread ID, process, window title and input values are not saved in the report.

## Evidence contract

`sourcePipeline.wheel` of `krasis.lab.agent-session/v19` adds the following counter.

- `focusRestoreFallbackAttempted`
- `focusRestoreFallbackSucceeded`
- `focusRestoreFallbackAttachFailed`
- `focusRestoreFallbackDetachFailed`
- `focusRestoreFallbackApiRejected`
- `focusRestoreFallbackVerificationLost`

The sum of the five outcomes must be exactly equal to the attempted. Fallback success cannot be greater
than the final `focusRestored`, and fallback failure sum cannot be greater than the final
`focusRestoreFailed`. Fallback success does not count the first general API rejection as the final focus
failure.

The terminal failure triple is classified as `api_rejected`, `verification_lost`, `thread_attach_failed`,
and `thread_detach_failed` under the `source-capture/focus-restore` phase. The strict pair checker is
`krasis.lab.agent-session-check/v16`, the phase 0 aggregate is `krasis.lab.phase0-check/v16`.

## Results

The new API is not used to restore normal focus. Only executions that Windows refuses to restore normally
use a short queue attachment, and the session continues only if the last saved HWND is confirmed to be the
actual foreground. Instead of hiding failures, aggregate and terminal failures are left for each cause.

Hosted tests only demonstrate normal path preference, single retry, always detach, non-terminal result on
success, and failure classification. Verification of v19 physical device is required to see whether r3's
`1/10` focus restoration in gram13 is improved and whether there are any side effects in menu·drag and
keyboard focus.

## Alternatives

- Demotes focus restore failures to skipped: Dismisses by pretending to succeed without verifying the
  actual keyboard focus owner.
- Maintain the thread attachment created when capture is activated during the session: Discarded because
  the input queue binding range is too large.
- `SetForegroundWindow` Infinite retry or increased delay: Repeatedly hijacks the user's focus and hides
  the cause.
- Hide the capture window first and leave it to Windows automatic focus selection: Dismissed as
  restoration of the saved application is not guaranteed.

## Verification gate

- Normal restoration should not increase the fallback counter.
- After general restoration is rejected, fallback success leaves attempted/succeeded `1/1` and final
  restored `1`, and the source hook and connection must not be terminated.
- Failure to attach, detach, retry API and verification must leave an accurate outcome and failure triple,
  hide the capture window, and exit safely.
- In gram13/HP15, a round trip without menu and drag must be performed at least `15` times, and all
  `droppedNotReady=0`, entry/return arms and commit/revoke must match.
- gram13 menu, mouse capture, and pressed input are still blocked before the request, and must be switched
  again when closed and rearmed.
- In HP15, pointer, click, drag, keyboard, and vertical/horizontal touchpad scroll should work and there
  should be no wheel left in the gram13 local application.
- After forced termination and peer disconnect, thread attachment, capture window, registration, and
  suppression should not remain.

## References

- [AttachThreadInput](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-attachthreadinput)
- [SetForegroundWindow](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setforegroundwindow)
