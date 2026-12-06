# ADR 0030: Keep the session if capture releases the foreground but exact focus cannot be restored

- Status: Experimental
- Owner: cherr
- Scope: Windows source capture deactivation, post-hide focus verification and Phase 0 evidence
- Relationship: ADR 0029's bounded focus restore fallback is maintained, but the terminal policy is
  narrowed. The two-phase entry and local interaction admission of ADR 0027 do not change.

## Context

2026-07-18 gram13's actual execution of `agent-session/v19` approved `19` among the boundary intent `23`
cases, and completed all approved `19/19` requests, grants, source activation, capture activation,
commits, and revokes. HP15 also completed the entry, return arm, and revoke `19/19`, and pointer `2615`
and wheel `284` were applied without injection failure. Capture entry foreground fallback was also
successful at `8/8` in gram13.

The remaining defect was return deactivation. Accurate saved-focus restoration of gram13 succeeded `14`
times out of `19` times and failed `5` times. The bounded focus fallback was successful only `3` out of
`8` times, and the remaining `5` times were API rejected. Of these, four were attributed to the
supervisor's `source-capture/focus-restore` failure, and during connection regeneration, the boundary
intent `4` became `droppedNotReady`. This is consistent with the experience of the user having to push the
left border several times. The maximum receive gaps on both sides are `1249ms` and `1352ms`, respectively,
which are smaller than the `3s` timeout, so network timeout is not the first divergence.

`SetForegroundWindow(savedFocus)` is a convenience operation that allows you to immediately reuse the
previous application. On the other hand, ending remote input and hiding the capture window to take
ownership of local input is a safe boundary. If you tie the two operations to the same terminal condition,
even if Windows refuses to restore the correct application focus, the normal peer session and source hook
are repeatedly regenerated.

## Decision

- The bounded attach/retry/detach fallback of normal `SetForegroundWindow(savedFocus)`, ADR and 0029 is
  executed first as is. Successful accurate saved-focus restoration is the best path.
- Even if accurate restoration fails, be sure to disable touchpad registration and hide the capture
  window.
- Immediately after hiding, check the foreground owner as aggregate-only.
  - It is non-zero and if it is not a capture window, it is `recovered`.
  - If there is no foreground owner, it is `unavailable`. Since the capture window has lost ownership, it
    is in a degraded state that can be selected again with a local click.
  - If the hidden capture window remains in the foreground, it is `capture_retained` and is a terminal
    failure.
- `recovered` and `unavailable` report accurate focus failure but do not terminate source hook, peer
  connection, or supervisor session.
- `AttachThreadInput(FALSE)` failure is terminal regardless of the post-hide result. This is because input
  queue attachments may remain. Deregistration failure and existing activation security failure also
  maintain the terminal policy.
- Hidden capture retention terminal failure is classified as
  `source-capture/focus-release/capture_retained`.
- HWND, thread ID, process ID, window title and input contents are not saved in the report.

## Evidence contract

`sourcePipeline.wheel` of `krasis.lab.agent-session/v20` adds the following counter.

- `postHideFocusAttempted`
- `postHideFocusRecovered`
- `postHideFocusUnavailable`
- `postHideFocusCaptureRetained`

The sum of the three outcomes must be equal to attempted, and attempted must be equal to
`focusRestoreFailed`. If accurate focus restoration has not failed, the post-hide counters are all `0`.
`postHideFocusCaptureRetained>0` or `focusRestoreFallbackDetachFailed>0` is an unsafe lifecycle.
Otherwise, if the restore failure is completely classified as recovered or unavailable, the source
pipeline is structurally valid. The sum of the four failure outcomes of the focus fallback must be exactly
the same as the final `focusRestoreFailed`.

The strict pair checker is `krasis.lab.agent-session-check/v17`, the phase 0 aggregate is
`krasis.lab.phase0-check/v17`.

## Results

Even if Windows does not return saved application focus, it will not re-create the connection if the
capture window has been placed in the foreground. Usability may be degraded since the user can return to
the exact previous application with no other local window or foreground, but it prevents cascading
failures where the next boundary intent is discarded due to a reconnect space.

The hosted test only proves accurate restore priority, non-terminal processing of degraded releases,
terminal processing of capture retention and detach failure, and counter totals. Verification of both v20
devices is required to see if connection interrupt and `droppedNotReady` in gram13 actually disappear.

## Alternatives

- All focus restoration failures continue to be treated as terminal: Dismissed because v19 created
  reconnection gaps and actual round-trip failures.
- Ignore all restore errors without recording: Dismissed because hidden capture retention and detach
  failure are also hidden.
- Repeat `SetForegroundWindow` until successful: Dismissed because it becomes a retry loop to bypass the
  Windows focus policy.
- Obtaining foreground permission by sending synthetic input to a saved application: Dismissed as it can
  forge user input and create side effects in the target application.

## Verification gate

- Normal restore and ADR 0029 fallback success will leave `focusRestored` as before and the post-hide
  counter should not increase.
- If capture release is confirmed after restore API or verification failure, both the failure counter and
  post-hide outcome must be left, but the source hook and peer connection must not be terminated.
- Hidden capture retention and thread detach failures must leave accurate terminal failure evidence.
- In gram13/HP15, round trips without menu and drag should be performed at least `15` times, and there
  should be no increase in local connection interrupt due to `droppedNotReady=0` and focus restore
  failure.
- In rounds where the exact focus is degraded, manually check whether the gram13 keyboard input target is
  a safe local window.
- There should be no regression in pointer, click, drag, keyboard of HP15 or touchpad scroll of
  vertical/horizontal.

## g170 restore refinement (retired in g171)

g169 device evidence shows four rejected attached restore calls where capture
remains foreground before and after detach, followed by NULL after hide. Five
subsequent activations start with NULL and fail. The degraded-release policy remains,
but one restoration-only queue-local activation is added inside the existing
successful attachment to reduce this failure chain.

After the attached SetForegroundWindow(savedFocus) call rejects, SetActiveWindow
is requested once only when the saved target is still valid, visible, enabled and
responsive to the existing probe; the exact target/peer is savedFocus; the run is
not terminal; and capture still owns foreground immediately before the request.
NULL, an external foreground, hidden/disabled/destroyed targets and capture
activation never use this path. No extra attachment cycle or synthesized input is
introduced. Diagnostics are optional and never gate this runtime operation.

The API return is not ownership proof. The saved target must be observed as actual
foreground while joined, and the existing ownership check after detach must also
pass. A lost post-detach observation uses only the existing bounded completion
probe; it does not repeat activation. Detach failure remains terminal regardless
of the earlier observation. If local activation is unverified, preserve the
original API rejection and degraded-hide policy. The existing native-call
responsiveness risk of joined queues remains; a finite call count does not prove
a wall-clock latency bound. Device verification is required before claiming the
click-recovery symptom is resolved.

g170 device observations exercised this request eleven times without observing
the saved target as foreground. g171 removes the cross-thread SetActiveWindow
request and its eligibility probes. Microsoft documents that a target created by
another thread sets the calling thread's active status to NULL. The existing
SetForegroundWindow/attach/detach path and degraded-hide policy remain. Historical
restoreActive fields remain readable, but g171 does not emit them.

## g171 prepare the capture's own active window

If foreground is still NULL after servicing pending activation messages, prepare
the capture owner's own window with SetActiveWindow once per transition wait.
The window must exist and no pending input-queue attachment may remain. Service
sent activation messages again and resample actual foreground before requesting
SetForegroundWindow. A newly observed external owner is returned to the existing
validated fallback; preparation never activates savedFocus or joins any queue.
Cancellation before or after preparation/dispatch stops further requests.

SetActiveWindow only prepares this thread's active-window state. Its return value
does not authorize remote capture; fresh foreground verification and the existing
active-commit gate remain required. The five 10ms polling attempts and outer
command deadline remain unchanged. There is no additional polling sleep or retry
cycle. Native-call latency and device improvement still require observation.

## g172 restore once after a verified release

g171 records twelve rejected saved-window restorations, NULL foreground after
hide, and six later activation failures. Its own-capture preparation does not
eliminate that failure class. g172 retains the pre-hide restore and, after a
fully active capture is hidden without cleanup failure, makes one additional
saved-window request only if foreground is freshly NULL. This uses the documented
no-foreground condition for SetForegroundWindow rather than activating another
thread's window with SetActiveWindow.

The original result must be APIRejected without attach/detach failure. The run
must not be terminal, active or registered, and no attachment may remain. The
saved target must be nonzero, distinct from capture, valid, visible, enabled and
responsive to the existing 100ms probe. Revalidate after that probe and refuse
if any other foreground owner appears. There is no queue attachment, synthetic
input, retry loop or additional hide. An accepted but still NULL request uses
at most one completion probe, then actual foreground is sampled again.

The original restore failure and fallback evidence remain intact. The optional
focus fields postHideRestoreMeasured, postHideRestoreAccepted,
postHideRestoreForeground and postHideRestoreMicros record the first request's
API acceptance, actual foreground category (1 NULL, 2 capture, 3 saved original,
4 other) and local elapsed span atomically. False acceptance is known when the
measured flag is true; absent fields are unobserved. A retired or quota-exhausted
attempt cannot receive the measurement or influence runtime behavior. Terminal
cancellation before the final observation leaves this detail unobserved.

The existing final post-hide observation still rejects hidden capture retention
and detach failure. An unverified retry with released capture remains degraded
and non-terminal. The span includes up to two 100ms probes; finite call counts
do not establish a wall-clock bound for native activation. The outer capture
command deadline remains unchanged. Device improvement and PIN regression still
require a fresh g172 two-device trial.

## References

- [SetActiveWindow](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setactivewindow)
- [Input queue synchronization](https://devblogs.microsoft.com/oldnewthing/20130607-00/?p=4143)
- [SetForegroundWindow restrictions](https://learn.microsoft.com/en-us/windows/win32/winmsg/window-features)
- [AttachThreadInput](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-attachthreadinput)
