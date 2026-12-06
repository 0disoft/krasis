# ADR 0023: Use the touchpad-capable window for wheel input during outbound control

- Status: Accepted
- Owner: cherr
- Scope: Phase 0 Windows source wheel delivery and foreground lifecycle
- Relationship: The permanent hook-owned wheel of ADR 0013 is replaced only in the active outbound
  section, and the diagnosis results of ADR 0022 are promoted to the production-shaped lab path. The
  foreground rejection fallback is owned by ADR 0028.

## Context

The `touchpad-surface` result of gram13 showed that the foreground touchpad-capable window received the
`PT_TOUCHPAD` pointer message `1850`, and in the same execution that passed it to `DefWindowProc`, it
received the legacy vertical wheel `396` and horizontal wheel `297`. The pointer type search failure and
foreground departure was `0`.

On the other hand, in the previous `agent-session/v12` active outbound, pointer movement and button
callback were alive, but in `WH_MOUSE_LL`, the synthesized hook and raw input wheel were all `0`, and the
two-finger scroll remained in the source local window. Therefore, you cannot get the touchpad wheel by
changing the queue or network again.

Windows 11 specifies that a touchpad-capable window receives the two-finger gesture `WM_POINTER`, and when
passed to `DefWindowProc`, it converts it to a system legacy mouse wheel message. If you use this
conversion without directly interpreting the gesture, you can use the current system conversion result
without duplicating the Interaction Context.

## Decision

- The source hook adds a dedicated OS thread and a hidden top-level tool window. There is only one window
  per source hook session and it is usually hidden.
- After the exact outbound lease grant, activate `SourceSession` first and then activate the capture
  window. If window activation fails, the source session is immediately deactivated and the runtime grant
  is fault cleaned up.
- Capture activation places the `24x24` topmost tool window covering the current cursor and performs show
  and foreground transitions behind `RegisterTouchpadCapableWindow(TRUE)`. Recheck the foreground
  conversion result with the actual `GetForegroundWindow`.
- The active source path only allows export of user32's named `RegisterTouchpadCapableWindow`. If there is
  no name, it fails as unsupported and the ordinal fallback is not called. The ordinal fallback of
  lab-only `touchpad-surface` is left only for API surface diagnosis.
- The active window's touchpad `WM_POINTER` is always passed on to `DefWindowProc`. Only the signed delta
  of `WM_MOUSEWHEEL` and `WM_MOUSEHWHEEL` received as a result is made into a normalized wheel action and
  offered as non-blocking to the source queue.
- Non-injected wheels observed by low-level hooks in active outbound are placed directly into the existing
  transmit queue and suppress delivery to the local window. Prevents Windows from routing the same input
  to the app under the stopped cursor.
- While the capture window owns the wheel, the untagged synthesized low-level hook wheel only observes and
  passes it through the hook chain. The touchpad's window message is enqueued once in the existing path.
- The Krasis/self-test tag wheel is swallowed by the low-level hook, preventing it from re-entering the
  capture window and remote queue.
- For local return, peer revoke, and session failure, the capture window is first disabled and then the
  source session is disabled. In this order, the window is alive, but only the queue does not create a
  closed section.
- Deactivation involves releasing touchpad registration, conditionally restoring the previous foreground
  window, and window hiding. If you hide the capture window first, the saved focus cannot be restored
  properly after Windows selects a different foreground owner, so restoration is attempted only when the
  capture window is still in the foreground and hidden regardless of success or failure. If the capture
  window is no longer in the foreground or the previous handle is invalid, restoration is skipped. Failure
  of the actual restoration attempt is promoted to source hook failure.
- When active capture receives `WM_ACTIVATE/WA_INACTIVE`, it immediately disables source suppression and
  discards queued input generation. The agent releases the current outbound lease from the write
  coordinator and notifies the peer with an existing revoke frame. New outbound activations are blocked
  until cleanup is completed, and owner threads and authenticated connections are reused after normal
  release. Native cleanup·peer notification failure follows the existing terminal failure path.
- Among source hook cancellations, unregister, focus restore, or window cleanup errors are not covered by
  the parent cancellation and are returned together.

## Evidence contract

Currently, `sourcePipeline.wheel` of `krasis.lab.agent-session/v21` maintains the counter confirmed in
v14, and adds bounded foreground activation fallback of ADR 0028, focus restore fallback of ADR 0029, and
post-hide focus release outcome of ADR 0030.

- `windowObserved`: Number of vertical/horizontal legacy wheels received from the active capture window
- `captureActivations`, `captureDeactivations`: Number of successful capture lifecycles
- `focusRestoreSkipped`, `focusRestored`, `focusRestoreFailed`: Focus results by deactivation of
  successful activation.
- `focusRestoreApiRejected`, `focusRestoreVerificationLost`: Counter for each cause, dividing the sum of
  failures by `SetForegroundWindow` rejection and contention that the foreground owner saved immediately
  after a successful call, respectively, was not confirmed. Cleanup of failed activations before
  foreground acquisition is not included in this lifecycle counter.
- `foregroundFallbackAttempted` and success·attach failure·detach failure·retry API
  rejection·re-verification loss counter: Single outcome of ADR 0028 fallback performed only when the
  normal foreground path fails.
- Five outcomes such as `focusRestoreFallbackAttempted`: Single outcome of ADR 0029 fallback performed
  only when normal saved-focus restoration fails.
- `postHideFocusAttempted` and recovered·unavailable·capture-retained outcome: The result of hiding the
  capture window after an exact restore failure. According to ADR 0030, the first two results are degraded
  and capture-retained is unsafe.

`mapped` cannot be greater than the sum of hook physical/synthesized and window observation. The clean
report must have the same number of captures, activation/deactivation, and the focus results of all
deactivations must be classified into exactly one.
`focusRestoreApiRejected+focusRestoreVerificationLost=focusRestoreFailed` and restore failure must all be
preserved as a post-hide outcome. There should be no capture-retained or thread detach failure.
`windowObserved>0 && sent=0` fails as `window_wheel_observed_without_forwarding`.

The strict pair checker is `krasis.lab.agent-session-check/v18`, the phase 0 aggregate is
`krasis.lab.phase0-check/v17`. The boundary handoff and failure origin evidence added by v15 are owned by
ADR 0024, and the v16 local menu admission is owned by ADR 0025, and the wheel owner and focus restoration
policies are not changed.

## Results

In the original implementation, the touchpad and external mouse wheel used the same window-owned queue
ingress active outbound. Currently non-injected hook wheels enqueue directly and then suppress local
scrolling.

Destination scroll operated in actual `agent-session/v13` of 2026-07-16 S-B source and S-A destination.
Source `windowObserved`, `queueAccepted`, `sent` and destination `wheels` all led to `601`, capture
activation/deactivation was `7/7`, and focus restore failure and injection failure were `0`. Both crash
guards also left a clean disarm and remaining `0`. The redacted execution log is at
`docs/experiments/results/2026-07-16-study-pair-v13.md`.

12 round-trip execution with the clean commit artifact of the same pair of 2026-07-17 left a safe guard
exit with destination entry/return arm `12/12`, source/destination wheel `57/57`, but one focus
restoration failed. v13 left this one case as `focusRestoreFailed` with no cause. v14 does not relax the
safety policy, but separates API rejection and post-call verification contention, leaving the next actual
device execution with the necessary cause for policy judgment.

Since the capture window takes the foreground, a small visible edge surface may appear in Phase 0. The
product UX that maintains the source's general application focus during remote control has not yet been
confirmed. Wails settings UI, tray, installer and autostart are outside the scope of this ADR.

### Fullscreen taskbar presentation

When the previous foreground window's client surface covers its monitor, mark
the capture window with `ITaskbarList2::MarkFullscreenWindow(TRUE)` before showing
or activating it. This preserves Shell fullscreen presentation while retaining
the verified touchpad wheel owner. A maximized work-area client is not fullscreen.
Inspect only client and monitor geometry; do not read window titles or browser content.

After restoring focus and hiding capture, clear its marking. Activation rollback
and repeated deactivation also clear it. Only the Krasis capture HWND is marked;
the browser HWND, Explorer taskbar windows, and global taskbar settings are not modified.
Shell API failure degrades presentation without interrupting input or weakening
foreground verification. Native hidden-window and lifecycle tests cover API
acceptance, ordering, normal windows, scaled/negative monitor coordinates, and rollback.
The reported YouTube fullscreen A-to-B behavior still requires a two-PC check.

Shell requests now run on one process-owned serialized COM worker with one
replaceable pending request. The capture owner waits at most 20ms per request;
this limits the input-side wait, not the duration of the native COM call itself.
Each owned capture HWND has a lifetime and request generation. Superseded results
cannot acknowledge later state, queued retired-window work is discarded, and a
new clear follows a late mark on the same worker. Native failure or timeout never
weakens input authorization or aborts input merely for presentation failure.
Even an unacknowledged mark must be followed by a clear at deactivation.

Product diagnostics retain fixed `source_presentation` codes for geometry,
client mark/clear waits and native mark/clear outcomes, with duration buckets.
They contain no HWND, application identity, title, screen content or native text.

Clearing failures get exactly one worker-side retry while the same window and
request generation are still current. Mark failures are not retried. Before
showing an ordinary capture and after returning, set `NonRudeHWND` on that owned
HWND; remove the hint for a newly observed fullscreen source. This preserves an
explicit normal-window policy while COM cleanup is delayed. A failed hint or
clear is diagnosed, never reported as acknowledged cleanup or made an input
failure. The outstanding clear is retained for the next transition.

- [MarkFullscreenWindow](https://learn.microsoft.com/en-us/windows/win32/api/shobjidl_core/nf-shobjidl_core-itaskbarlist2-markfullscreenwindow)

## Alternatives

- Direct pan delta calculation with raw pointer update: Dismissed because system gesture settings and
  inertia must be reimplemented.
- Direct gesture recognition through Interaction Context: Although it is a long-term product candidate,
  the scope of implementation and verification is larger than the currently confirmed `DefWindowProc`
  legacy conversion, so it is put on hold.
- For the same event, a low-level hook and a window each generate a wheel payload: this is rejected
  because one notch from an external mouse can be delivered twice.
- Ignore foreground transition failure and maintain session: Dismiss because touchpad scroll pretends to
  succeed in existing defects remaining in the local application.
- Forcibly taking the foreground with `AttachThreadInput` risks coupling thread input queues and failing
  to restore them. Phase 0 does not use this approach in the normal path or for a whole session. After
  2026-07-18 v17 recorded `6/8` foreground API rejections during normal interaction, ADR 0028
  experimentally allowed only a fallback with a single retry followed by immediate detachment.

## Verification gate

- gram13 touchpad vertical/horizontal scroll operates on HP15 and does not remain in the gram13 local
  window.
- A notch on a regular mouse wheel connected to gram13 is applied only once on HP15.
- In the source report, the sum of `captureActivations>=1`, `captureActivations=captureDeactivations`, and
  focus results must be equal to deactivation. If there is a restore failure, it should all be classified
  as a post-hide outcome, and there should be no capture-retained or thread detach failure.
- `windowObserved` must be a positive number for the touchpad window path, and `hookObserved` must be a
  positive number for the non-injected mouse hook path. In both cases, `mapped`, `queueAccepted`, `sent`
  and destination `wheels` must be positive numbers.
- After return, the previous source focus must be restored/skipped or classified as degraded to post-hide
  release, and the capture surface must disappear.
- If you switch to another window while active, the session ends with source-hook failure and both sides
  must converge to `LOCAL`.
- After forced shutdown and peer disconnect, no capture window, touchpad registration, or suppression
  should remain.

The basic touchpad transmission part of the first, third and fourth gates passed in 2026-07-16 S-A/S-B
execution. Separation of horizontal scroll, single application of external mouse, and the last three fault
gates are still open.

## References

- [RegisterTouchpadCapableWindow](https://learn.microsoft.com/en-us/windows/win32/input-precisiontouchpad/registertouchpadcapable)
- [SetForegroundWindow](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setforegroundwindow)
