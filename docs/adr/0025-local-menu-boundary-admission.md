# ADR 0025: Do not request remote handoff during a local Windows menu loop

- Status: Accepted
- Owner: cherr
- Scope: Windows source boundary admission, Phase 0 control-flow evidence and failure code priority
- Relationship: ADR extends the boundary classification of 0024. The touchpad capture owner of ADR 0023 is
  maintained. Here, the reserved two-phase handoff was adopted by ADR 0027.

## Context

2026-07-17 S-B/S-A When the local context menu of gram13 was not opened during v15 control execution, all
boundary intents of 14 were completed, including request, grant, source capture activation, and revoke.
When I tried 8 times with the gram13 context menu open on the same build and device, both request and
remote entry were completed 8 times, but source capture activation failed 8 times and revoke was never
completed. HP15 committed entry 8 and then recorded input 0 and revoke 0. Both crash guards were clean.

Therefore, `insufficient_liveness_evidence` running the menu opened was not the initial cause. The modal
menu loop of the Windows foreground thread prevented foreground activation of the touchpad-capable capture
window, and the destination, which had already committed an entry, waited for the connection to terminate
without the source being ready. Changing this sequence by retrying the network or adjusting the rearm
distance only hides the cause.

Microsoft's
[`GetGUIThreadInfo`](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-getguithreadinfo)
contract returns foreground thread information from threads ID `0` and exposes the active menu state to
`GUI_INMENUMODE`, `GUI_SYSTEMMENUMODE`, and `GUI_POPUPMENUMODE`.

## Decision

### Current bounded dismissal policy

The implementation now attempts one bounded cancellation of an idle native menu
and rechecks the same foreground owner before crossing. An unknown mouse capture
is not a menu: cancel it only after a local right-button release on that same
foreground owner, when the captured HWND is a distinct owned tool/nonactivating
popup. Any other mouse button or keyboard event clears that gesture evidence.
Dragging, held input, an unowned overlay and an ordinary captured control remain
blocked without a cancellation message. Unrecognized custom menus may require
manual dismissal; they must not justify canceling another application's mode.
These rules supersede the historical blanket no-dismiss policy below.

- After checking outbound readiness, the source boundary orchestrator checks the menu status of the
  Windows foreground GUI thread before creating identity and writing the request.
- If any of the three menu flags are turned on, the intent is classified as `blockedLocalMenu` and no
  identity is created or peer request is sent. Destination cursor entry also does not occur.
- If the menu status query itself fails, it is not allowed. It is classified as `admissionFailed` and the
  session is terminated as fail-closed.
- Krasis does not automatically close local menus, steal the foreground repeatedly, or blindly retry the
  same intent. Blocked intents follow the rearm rules of the existing boundary detector, so they are
  retried only when the user moves the cursor inward and reaches the boundary again.
- `blockedLocalMenu` is an intended safety cutoff and does not count as a stage failure or not-ready drop.
  For boundary conservation, use
  `admitted + droppedNotReady + blockedLocalMenu + admissionFailed = queued`.
- The strict JSON contract is raised to `krasis.lab.agent-session/v16`, the pair checker is raised to
  `krasis.lab.agent-session-check/v13`, and the phase 0 aggregate is raised to
  `krasis.lab.phase0-check/v13`.
- The report's representative failure code first evaluates structurally valid control-flow/failure
  evidence and stage failure, and then evaluates lack of liveness. Ensures that capture activation
  failures are not masked by lack of heartbeat samples.

## Results

Even if the border is touched while the local context menu is open, the other device's cursor does not
enter first. Close the menu, rearm inward, and attempt a normal handoff when the border is reached again.
Menu query failures also converge to local failures rather than remote half-entries.

This decision prevents the reproduction condition of the current fault, but does not make the handoff
itself atomic. Contention remains when a new menu is opened immediately after a menu query or when capture
activation fails for other reasons. Two-phase handoff based on prepare/commit or rollback ACK, which
prioritizes source capture readiness over destination entry commit, is handled as a separate ADR and
protocol change.

## Alternatives

- Automatically dismiss context menu: destroys user UI state and does not generalize to other modal
  surfaces.
- `SetForegroundWindow` Repeated retry: It becomes a timing loop to bypass the foreground rule and
  increases the destination half-entry time, so it is rejected.
- Only adds cursor rollback when source activation fails after destination entry: It is not secure as
  there is no protocol ACK to distinguish between the current generation and user cursor movement, so it
  is reserved.
- Immediately introduce a two-phase handoff: the final direction is stronger, but the control protocol and
  recovery semantics change together, so it is beyond the bounded fix of this reproduction defect.

## Verification gate

- The unit test verifies that each of the three menu flags is blocked before identity creation and
  `BeginBoundary`.
- Menu query errors should be classified as `admissionFailed` and fail-closed session errors.
- The report test verifies that `blockedLocalMenu` is included in boundary conservation but does not cause
  stage failure or not-ready drop.
- The failure priority test verifies whether `control_flow_failure_observed` is the representative code if
  there is valid capture failure evidence even if the heartbeat is 0.
- Actual S-B/S-A execution performs menu-free round-tripping and menu-open blocking, respectively, with
  the same clean v16 build. When running menu-open, it should be S-B `blockedLocalMenu>0`, request write
  0, and S-A entry 0.
