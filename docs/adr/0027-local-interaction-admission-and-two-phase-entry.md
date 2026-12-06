# ADR 0027: Block handoff during local interaction and use two-phase destination entry

- Status: Accepted
- Owner: cherr
- Scope: Windows source boundary admission, ordered control protocol, lease state machine, Phase 0
  evidence
- Relationship: Extend cursor prepare/rollback of ADR 0009 to wire commit and maintain touchpad capture
  owner of ADR 0023. ADR 0025 adopts the two-phase handoff that was subsequently reserved. The capture
  foreground fallback is owned by ADR 0028 and does not change the boundary of this commit/abort.

## Context

2026-07-17 Gram13's launcher log `EDIT` Execution to pass the left border after dragging text in the
control completed boundary request, grant, and source session apply 10 times, but touchpad capture
activation succeeded only 3 times and failed 7 times. `blockedLocalMenu` was 0. ADR 0025 guard, which only
checks the menu flag of the Windows foreground thread, did not classify `GUITHREADINFO.hwndCapture`,
`GUI_INMOVESIZE` and the currently pressed input.

The existing wire order confirmed the cursor entry and `INBOUND_ACTIVE` immediately after destination
wrote `LeaseGrant`. Afterwards, if source capture activation fails, the destination has already entered,
but the source has become a half-entry where input cannot be sent. It is not possible to eliminate
contention in which the foreground state changes immediately after the admission check by simply
enumerating menu, drag, and move/size loop.

## Decision

### Local admission

- The source boundary gate checks the foreground `GUITHREADINFO` and async key state once before creating
  the request and outbound identity.
- The menu flag is classified as `blockedLocalMenu`.
- `hwndCapture != 0`, `GUI_INMOVESIZE` or `hwndMoveSize != 0`, the currently pressed key or mouse button
  is classified as `blockedMouseCapture`, `blockedMoveSize`, and `blockedPressedInput`, respectively. The
  sum of the three counters must be equal to `blockedLocalInteraction`.
- Blocked intents do not send requests or create identities. Inquiry failures and undefined decisions are
  processed as fail-closed with `admissionFailed`.
- Krasis does not forcibly release local capture or automatically cancel menus and drags. The user must
  place the input and move the cursor inward to rearm the boundary detector.

### Two-phase entry

- The control payload version is `3` and the ordered wire commands are `LeaseRequest`, `LeaseGrant`,
  `LeaseReject`, `LeaseCommit`, `LeaseAbort`, and `LeaseRevoke`.
- The destination prepares a return detector and cursor entry in the approved request, transitions the
  runtime to `INBOUND_PENDING`, and writes `LeaseGrant`. At this point, the cursor entry is not committed
  and no input is received.
- The source applies the exact session, lease, and epoch grants and then activates both the source session
  and the touchpad capture window. If preparation is successful, `LeaseCommit` of the same identity is
  written first, and subsequent input in an ordered connection cannot precede commit.
- If source activation fails, use `LeaseAbort` and return source runtime and suppression to `LOCAL`. The
  destination rolls back the prepared entry at the exact abort and disarms the return detector.
- The destination commits `INBOUND_ACTIVE` and cursor entry only after receiving the exact commit.
  Identity mismatch and duplicate transition of commit or abort are protocol failures.
- Grant write failure, commit/abort write outcome unknown, EOF, or session termination rolls back the
  pending entry in the bounded cleanup context. Blind retry is not performed.

### Contract with Evidence

- Capture activation failure is classified as exactly one of `captureActivationSetupFailed`,
  `captureActivationApiRejected`, and `captureActivationVerificationLost`.
- Control-flow evidence includes commit/abort write results, destination commit/abort receive,
  `entryPrepareAttempted` and successful prepare, commit/rollback attempts. Even if prepare itself fails,
  some cursors may have moved, so all prepare attempts must be preserved as commit or rollback attempts.
- The strict JSON contract is `krasis.lab.agent-session/v21`, the pair checker is
  `krasis.lab.agent-session-check/v18`, and the phase 0 aggregate is `krasis.lab.phase0-check/v17`.

## State transition

| Current status | event | next state | main effect |
| --- | --- | --- | --- |
| `LOCAL` | `INBOUND_LEASE_PREPARED` | `INBOUND_PENDING` | Cursor and return detector are prepared, input is disabled |
| `INBOUND_PENDING` | `INBOUND_LEASE_COMMITTED` | `INBOUND_ACTIVE` | inbound input active, cursor entry commit |
| `INBOUND_PENDING` | `INBOUND_LEASE_ABORTED` | `LOCAL` convergence | prepared cursor rollback, return detector disarm |
| `PENDING` or `OUTBOUND_ACTIVE` | `OUTBOUND_LEASE_ABORTED` | `LOCAL` convergence | Disable source suppression and capture |

`FAULT_DETECTED` and connection cleanup also converge `INBOUND_PENDING` to `LOCAL`, and prepared cursor
rollback is owned by `LeaseResponder`.

## Results

Even if source capture is not prepared due to local drag or menu, the destination cursor does not enter
first. A simple admission guard and wire commit prevent different contention windows. The report can
isolate whether the user pressed a button, whether the foreground control owned the mouse capture, or
whether Windows rejected the foreground API.

## Alternatives

- `SetForegroundWindow` retry: Repeatedly takes away the user's foreground and increases the half-entry
  time to dismiss.
- Forced call of `ReleaseCapture`: The gesture of another process cannot be safely released and the user's
  drag is destroyed and dismissed.
- Expand only admission guard: The TOCTOU contention whose status changes immediately after the inspection
  remains and is dismissed.
- Only use connection close in case of source failure without commit: Destination cleanup is possible, but
  normal connection is discarded every time and `LeaseAbort` is explicitly placed to hide the cause of
  failure.

## Verification gate

- Menu, mouse capture, pressed input, and move/size decision are blocked before identity and request,
  respectively.
- Control payload v3 rounds-trip verifies the exact identity and lease requirements of commit and abort.
- The destination must be `INBOUND_PENDING` and entry 0 after the grant, and `INBOUND_ACTIVE` and entry 1
  after the commit.
- If source capture fails, you must use abort and rollback both runtime and cursor to `LOCAL`.
- Pending EOF and malformed commits should not leave cursors or return detectors.
- Must pass full Go test, vet, lab·launcher build, and physical-device verification of both devices.
