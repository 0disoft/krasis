# Domain model

- Status: Active
- Phase 1 status: `COMPLETE`

## Core entities

- `DeviceIdentity`: Persistent identity of local device
- `TrustedPeer`: User-approved partner device and trust status
- `PairingSession`: Mutual verification process for a limited time
- `OperationalSession`: One-time security and order boundaries for the current connection
- `ControlLease`: Exclusive rights indicating which device owns input in which direction
- `InputStream`: Normalized input flow divided into session, epoch and sequence
- `PressedState`: Keys and buttons that are held remotely or whose release is not yet certain
- `DisplayGeometry`: Active display and border placement
- `PeerConfig`: User settings and connection policies

The durable expression of `TrustedPeer` is the record of the `krasis.trust-store/v1` document. The
fingerprint and certificate role are identity, alias is a display name, `allowInboundControl` is an
explicit capability, and `revokedAt` is a revocation evidence that is not deleted. Do not restore a revoked record by importing the same fingerprint again.

## Phase 1 contract

`transitionRules` of `internal/control/lease.go` is the executable source of truth for the control lifecycle. Applications and adapters provide snapshots
and events to this table instead of assigning state directly. The
table below is the only written contract that translates the rules into a human reviewable format. When
changing the rule, the code, `TestTransitionTable`, and this table must be changed together in one PR.

The minimal set of states is `LOCAL`, `PENDING`, `INBOUND_PENDING`, `OUTBOUND_ACTIVE`, `INBOUND_ACTIVE`,
`REVOKING`, and `FAULT`.

| Current status | Event | next state | prerequisite | Effect |
| --- | --- | --- | --- | --- |
| `LOCAL` | `OUTBOUND_INTENT_DETECTED` | `PENDING` | New session, no lease | None |
| `PENDING` | `OUTBOUND_LEASE_GRANTED` | `OUTBOUND_ACTIVE` | Pending session matches, new lease exists | `BEGIN_OUTBOUND` |
| `PENDING` | `OUTBOUND_LEASE_REJECTED` | `REVOKING` | Matches pending session, no lease | `STOP_REMOTE_CONTROL`, `RELEASE_ALL` |
| `PENDING` | `OUTBOUND_LEASE_ABORTED` | `REVOKING` | Pending session matches, lease exists | `STOP_REMOTE_CONTROL`, `RELEASE_ALL` |
| `OUTBOUND_ACTIVE` | `OUTBOUND_LEASE_ABORTED` | `REVOKING` | Both current session and lease match | `STOP_REMOTE_CONTROL`, `RELEASE_ALL` |
| `LOCAL` | `INBOUND_LEASE_PREPARED` | `INBOUND_PENDING` | New session and lease exist | None |
| `INBOUND_PENDING` | `INBOUND_LEASE_COMMITTED` | `INBOUND_ACTIVE` | Both prepared sessions and leases match | `BEGIN_INBOUND` |
| `INBOUND_PENDING` | `INBOUND_LEASE_ABORTED` | `REVOKING` | Both prepared sessions and leases match | `STOP_REMOTE_CONTROL`, `RELEASE_ALL` |
| `PENDING` | `REVOKE_REQUESTED` | `REVOKING` | Current pending ownership | `STOP_REMOTE_CONTROL`, `REVOKE_LEASE`, `RELEASE_ALL` |
| `INBOUND_PENDING` | `REVOKE_REQUESTED` | `REVOKING` | inbound ownership not yet committed | `STOP_REMOTE_CONTROL`, `RELEASE_ALL` |
| `OUTBOUND_ACTIVE`, `INBOUND_ACTIVE` | `REVOKE_REQUESTED` | `REVOKING` | Current active ownership | `STOP_REMOTE_CONTROL`, `REVOKE_LEASE`, `RELEASE_ALL` |
| `PENDING` | `FAULT_DETECTED` | `FAULT` | Current pending ownership | `STOP_REMOTE_CONTROL`, `REVOKE_LEASE`, `RELEASE_ALL` |
| `INBOUND_PENDING` | `FAULT_DETECTED` | `FAULT` | inbound ownership not yet committed | `STOP_REMOTE_CONTROL`, `RELEASE_ALL` |
| `OUTBOUND_ACTIVE`, `INBOUND_ACTIVE` | `FAULT_DETECTED` | `FAULT` | Current active ownership | `STOP_REMOTE_CONTROL`, `REVOKE_LEASE`, `RELEASE_ALL` |
| `REVOKING` | `FAULT_DETECTED` | `FAULT` | Additional faults during cleanup | `STOP_REMOTE_CONTROL`, `REVOKE_LEASE`, `RELEASE_ALL` |
| `FAULT` | `FAULT_DETECTED` | `FAULT` | cleanup retry | `RELEASE_ALL` |
| `REVOKING`, `FAULT` | `RELEASE_ALL_SUCCEEDED` | `LOCAL` | release complete | Remove session and lease, `RESUME_LOCAL` |
| `REVOKING` | `RELEASE_ALL_FAILED` | `FAULT` | Part or all release failed | `RELEASE_ALL` Retry |
| `FAULT` | `RELEASE_ALL_FAILED` | `FAULT` | release retry failed | `RELEASE_ALL` Retry |

`EventInboundLeaseGranted` is not a direct transition of the table. This is a convenience boundary
provided by `SessionRuntime.GrantInbound`, and internally `PrepareInbound` and `CommitInbound` are
executed in order. If source activation or wire write fails after preparation, `AbortInbound` cleans up
`INBOUND_PENDING`. Implementations that skip this step 2 boundary and change directly from `LOCAL` to
`INBOUND_ACTIVE` are not allowed.

`SessionID` is a newly created application input for each connection, and `LeaseID` is a control
identifier approved by the peer. Outbound grant and abort, inbound commit and abort check the exact
identity required by the corresponding step. When returning to `LOCAL`, both session and lease are
deleted, so reconnection cannot take over the previous lease. All successful transitions increment
snapshot `Version` to exactly 1, and rejected events create snapshots and have no effect.

`Edge` of the outbound boundary intent is the direction beyond the source. `RIGHT` means entering the left
edge of the destination, and `LEFT` means entering the right edge of the destination. Edge only runs on
`LeaseRequest` and does not replace lease identity or authority.

Transition effects only refer to internal process operations such as local input suppression, activation,
lease registry invalidation, and `ReleaseAll`. Wire request, grant, reject, abort, revoke and input write
are performed outside of the runtime lock by the peer session orchestrator that receives the transition
results and runtime snapshot.

## Input stream gate

`internal/control.InputStream` owns `SessionID` in active connection, one-time `Epoch` and `Sequence` to
be received exactly next time. The first sequence is `1`, and only the following values that exactly
match the current session and epoch are accepted.

- The envelope of the previous session is rejected as `ErrStaleSession`.
- The envelope of the previous epoch is rejected as `ErrStaleEpoch`.
- `Sequence < NextSequence` is considered a duplicate or reverse order arrival and is rejected as
  `ErrDuplicateInput`.
- `Sequence > NextSequence` is considered lost or arrived earlier and is rejected as
  `ErrInputSequenceGap`.
- A rejected envelope does not advance the stream snapshot and does not execute the payload.
- When the sequence reaches just before wraparound, the session is discarded with `ErrStreamExhausted`.

The application runtime promotes errors that cannot determine the safety of the stream, such as stale
identity, gap, or injection failure, to faults in the current session and converges to `ReleaseAll`
followed by `LOCAL`. Only continuous input from an exact retired session that has already completed a
normal local return is drained without injection. This exception is intended to prevent a late-arriving,
already-transmitted frame from faulting a new session, and does not apply to other sessions or epochs.

The outbound source creates a session and an epoch together in `SessionRuntime.BeginOutbound` and owns
`PENDING` to `OutboundStream`. Only grants containing the same session and epoch can be converted to
`OUTBOUND_ACTIVE`, and the sequence is monotonically increased from `1`. If the transmission result of the
reserved sequence is uncertain, the entire session is discarded without reusing the value.

Reconnection starts with new `SessionID`, new `Epoch`, sequence `1` after the previous runtime reaches
`LOCAL`. The previous session's envelope, heartbeat, return intent, and revoke cannot be revoked or
revoked under new ownership.

## Normalized input action

`InputAction` represents keyboard key down/up, mouse button down/up, relative pointer move and
horizontal/vertical wheel delta. Keys and buttons only have opaque codes and cannot have deltas, while
moves and wheels require no code and at least one non-zero delta.

Windows keyboard code inserts the non-zero scan code of the low-level hook into the lower bit 16 and
indicates whether the extended-key is present with one bit 16. The remaining upper bits are prohibited.
The destination is not reinterpreted as a virtual-key, but is injected using `KEYEVENTF_SCANCODE` and,
when necessary, `KEYEVENTF_EXTENDEDKEY`. The mouse button code only allows `1=left`, `2=right`,
`3=middle`, `4=X1`, and `5=X2`. This mapping is an execution contract shared by transport payload and
`PressedState`.

After verifying the action, the application approves the current session, epoch, and sequence and calls
the adapter within the same `SessionRuntime` serial boundary. If the adapter call fails, the session is
fault-cleaned without retrying the approved sequence.

## Peer liveness

`PeerLiveness` currently has a local observation time of `SessionID` and the last acknowledged heartbeat
or currently processed inbound input (ADR 0071). The timeout value is not a domain constant, but a value
delivered by the application in actual measurements or settings. When the deadline is reached, a
`FAULT_DETECTED` event is created, and the heartbeat of the previous session and observations that have
moved backward in time do not update the liveness.

It does not trust the wall clock sent by the peer and uses the local received time. Actual timer
ownership, heartbeat cadence, and product timeout values are determined through transport and
performance experiments.

## PressedState and ReleaseAll

`PressedState` records normalized tokens of keyboard keys and mouse buttons in memory to remotely reflect
down. The keyboard token uses the above scan-code encoding, and the mouse token uses a closed button code
set.

- Before down injection, the token is recorded first.
- Repeated downing of the same token does not duplicate the state.
- The token is removed only after the up injection is successful.
- Repeated ups of the same token do not change any state.
- `ReleaseAll` attempts all tokens in the reverse order of the first down and continues to release the
  rest even after intermediate failure.
- Only successful tokens are removed, and failed tokens are kept for the next retry.
- `ReleaseAll` in an empty state produces no input.
- If there is even one release left, it does not pretend that `LOCAL` is completed and retry at `FAULT`.

`PressedState` is not the raw input log. It is used only for in-memory recovery responsibilities and does
not duplicate token codes in support bundles, diagnostic output, and general logs. In Phase 0
`agent-session`, a separate crash guard process replicates only the same normalized token set to memory.
The agent receives `PREPARE_PRESS` ACK before down injection, and receives `RELEASED` ACK after successful
up injection. To terminate the guard, including pipe EOF, the reverse order `ReleaseAll` of the remaining
tokens is performed first. A durable file journal and product installation lifetime policy were not
introduced.

## Screen border intent

`BoundaryDetector` monitors one `LEFT` or `RIGHT` edge for one peer arrangement. It explicitly receives
the virtual screen's left coordinates, width, activation gap, and rearm distance, and also supports
negative virtual-screen coordinates. The pointer moves in the edge direction, reaches the activation band,
and creates an intent once only when the physical key/button pressed set is empty. After the intent, it
must move to the inner rearm distance to become armed again.

MVP does not allow switching across screens while pressing a key or mouse button. The edge intent itself
does not initiate a lease or suppression and only activates the source session after the application
orchestrator confirms peer preparation and grant.

Application's `SessionRuntime` serializes access to `ControlLease`, `InputStream`, `OutboundStream`,
`PeerLiveness`, and `PressedState` under one lock. The use of directly sharing value objects and
coordinator functions among multiple goroutines outside the runtime is not supported. Effects and input
ports called by the runtime must not re-enter the same runtime.

## Conclusive verification basis

Phase 1 completion judgment is directly based on the following tests that do not depend on Win32 hook,
`SendInput`, actual TCP, TLS and physical hardware.

| contract | Implementation | Direct verification |
| --- | --- | --- |
| All control transfers and effects | `internal/control/lease.go` | `TestTransitionTable` fixes the rule number and all transitions to 1:1. |
| Refusal of stale sessions and leases | `control.Apply` guard | `TestOutboundGrantRejectsStaleSession`, `TestActiveLeaseEventsRejectStaleLease` |
| Invalid transitions do not create states or effects | `control.Apply` | `TestInvalidTransitionProducesNoResult`, `TestInvalidSnapshotCannotTransition` |
| New session does not reuse old lease | Remove identity when release is successful | `TestNewSessionDoesNotReuseReleasedLease` |
| Only exact next sequence is approved | `InputStream.Accept` | `TestInputStreamAcceptsOnlyExactNextSequence` |
| Stale, duplicate, reverse order, loss and gap are rejected without moving forward | `InputStream.Accept` | `TestInputStreamRejectsUnsafeEnvelopesWithoutAdvancing` |
| Reconnection requires a new session and epoch | `NewInputStream` | `TestInputStreamRequiresNewEpochAfterReconnect` |
| Block sequence wraparound | `InputStream.Accept` | `TestInputStreamRefusesSequenceWraparound` |
| Iterative down/up idempotency and reverse release plan | `PressedState` | `TestPressedStateMakesRepeatedDownAndUpIdempotent`, `TestPressedStatePlansReversePressOrder` |
| Release failure: Save only the token and retry | `application.ReleaseAll` | `TestReleaseAllContinuesAfterFailureAndRetainsOnlyFailedTokens` |
| Stability of full and empty releases | `application.ReleaseAll` | `TestReleaseAllReleasesInReverseOrderAndClearsState`, `TestReleaseAllIsIdempotentWhenNothingIsPressed` |
| gap, stale heartbeat and fail-safe after injection failure `LOCAL` | `SessionRuntime` | `TestSessionRuntimeSequenceGapFailsSafe`, `TestSessionRuntimeStaleHeartbeatFailsSafe`, `TestSessionRuntimeInjectionFailureReleasesRecordedPress` |
| Remove ownership after exact revoke and local return | `SessionRuntime` | `TestSessionRuntimeAcceptsExactPeerRevoke`, `TestSessionRuntimeRevokesExactLocalReturn` |
| Late retired inputs drain without injection, other identities are rejected | `SessionRuntime` | `TestSessionRuntimeDrainsOrderedInputAfterLocalReturnWithoutInjection` |
| stale return does not destroy the current lease | `SessionRuntime` | `TestSessionRuntimeIgnoresStaleLocalReturnWithoutDestroyingCurrentLease` |

`TestPeerSessionsReconnectWithNewSessionAndEpoch` and `TestPeerSessionsRejectStaleInputAfterReconnect` are
auxiliary integration bases that actually use framed streams. These two tests do not replace the pure
model test above, but only check that the session orchestration adheres to the same contract.

## Invariants

- There is only one active `ControlLease` at one runtime.
- The new `OperationalSession` does not reuse previous sessions, epochs, leases and sequences.
- `INBOUND_ACTIVE` is reached only after both prepare and commit have passed.
- `PressedState` Changes are recorded in a recoverable form before input injection.
- The completion status of revoke and fault is `LOCAL`, and `ReleaseAll` is executed before that.
- The remaining release status is not recorded as `LOCAL`.
- Unknown events, sessions, leases, epochs, or sequences are not executed.
