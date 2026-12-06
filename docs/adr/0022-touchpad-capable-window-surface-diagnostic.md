# ADR 0022: Diagnose the Precision Touchpad pointer surface separately

- Status: Accepted
- Owner: cherr
- Scope: Phase 0 Windows 11 Precision Touchpad Diagnostics
- Relationship: Supplements the hook/raw input diagnosis of ADR 0019 and 0021 and does not change the
  production wheel owner.

## Context

As a result of actually running `agent-session/v12` in gram13, pointer move `290` and button `4` in the
remote active section were observed in the source hook and delivered to HP15. In the same section,
two-finger vertical/horizontal scroll operated in the local window of gram13, but `hookObserved`,
`synthesizedObserved`, and `rawObserved` of `sourcePipeline.wheel` were all `0`. The destination wheel was
also `0`.

Therefore, this reproduction is not a case where the entire network, source queue, and destination
injection are dead. The low-level mouse hook was also continuously receiving move and button callbacks. If
you change the mapper or queue again without first checking whether the Precision Touchpad gesture is
exposed outside the current observation boundary, the schema will increase without touching the cause.

`RegisterTouchpadCapableWindow` of Windows 11 allows the registered top-level window to receive
`WM_POINTER` input of a two-finger gesture. If you pass the pointer message to `DefWindowProc`, legacy
mouse wheel conversion may occur. This API is only for Windows 11 desktop app and has user32 ordinal
`2689` fallback.

## Decision

- Add the lab-only `touchpad-surface` command. Network, peer credential, hook suppression and
  `agent-session` are not used.
- The command creates a visible top-level window in the dedicated OS thread, raises it to the foreground,
  and calls `RegisterTouchpadCapableWindow(TRUE)`.
- Counts `WM_POINTERDOWN`, `WM_POINTERUPDATE`, `WM_POINTERUP`, enter/leave/capture-changed and pointer
  vertical/horizontal wheel messages. In each message, `GetPointerType` is immediately called and only
  `PT_TOUCHPAD` is counted.
- All pointer messages are aggregated and then passed on to `DefWindowProc`. Legacy `WM_MOUSEWHEEL` and
  `WM_MOUSEHWHEEL` are also counted as separate aggregates, but there is no causality attached to whether
  it is an external mouse or a `DefWindowProc` conversion.
- The report does not store pointer ID, coordinates, delta, timestamp, device path, window handle, and raw
  message.
- If the foreground is lost during execution or the `PT_TOUCHPAD` pointer is not confirmed at all, it is
  not passed. Results in which only the legacy wheel is observed are preserved as cause analysis data, but
  are not classified as success.
- Cleanup is the order of deregistering the touchpad, destroying the window, and declassing. Window close,
  escape and context cancellation leave a bounded partial report.
- The production wheel payload owner will not be transferred to `WM_POINTER` based solely on this
  diagnosis result. Changes to production routes require follow-up ADR that verifies active lease, local
  suppression, duplication prevention, sequencing, queue overflow, and destination injection.

## Results

If `POINTER_ONLY` or `POINTER_AND_LEGACY` and `touchpadConfirmed>0`, we get the following implementation
evidence that the gram13 two-finger gesture exists on the Precision Touchpad pointer surface outside the
current hook·Raw Input boundary. `LEGACY_ONLY` only means that a legacy message was seen and does not
prove the device or conversion path of the message. For `NEITHER`, the window is in the foreground and the
user must actually perform a gesture, and then check again the boundary of API/driver.

This command intentionally makes the visible window the foreground. Since it may take away focus if
executed during normal work, it should only be used in a saved, empty test environment. In a build without
Windows 10 or API export, it exits with an unsupported exit.

## Alternatives

- Change the `WH_MOUSE_LL` lifecycle again: move and button callback are alive in the same execution, so
  it is suspended because it cannot account for the fact that only the wheel is missing.
- Immediately promote Raw Input wheel to production owner: Dismissed because it was `rawObserved=0` in
  active execution.
- Replicating the Deskflow implementation: Deskflow also relies on the wheel message of the low-level
  mouse hook for the default Windows path, and is currently rejected as failing to account for the missing
  surface of gram13.
- pointer ID, raw storage of coordinates and delta: Dismissed as it is unnecessary for diagnosis and only
  increases exposure of personal information and input trajectory.

## Verification gate

- In gram13, the visible test window is kept in the foreground for 15 seconds and vertical/horizontal
  two-finger scroll is performed respectively.
- Check whether `api.registerAvailable`, `api.pointerTypeAvailable`, `api.registered`, `window.created`,
  and `window.foregroundObserved` are all `true` and `window.deactivations=0`.
- Requires `pointer.touchpadConfirmed>0`, `completed=true`, `passed=true` and an empty `failureCodes`.
- Unit tests of the same artifact verify pointer type aggregation, legacy-only failure, foreground loss,
  unsupported API, no-overwrite, and aggregate privacy. The hosted CI does not require actual touchpad
  input or foreground acquisition as a success condition.

## References

- [RegisterTouchpadCapableWindow](https://learn.microsoft.com/en-us/windows/win32/input-precisiontouchpad/registertouchpadcapable)
- [Precision Touchpad programming guide](https://learn.microsoft.com/en-us/windows/win32/input-precisiontouchpad/precision-touchpad-guide)
