# Agent management revocation contract

- Status: Active application and local transport contract
- Version: `krasis.agent.control-revoke/v1`
- Decision: `docs/adr/0034-exact-active-lease-management-revocation.md`
- CLI adapter: exact-active control commands remain a follow-up to the product CLI projection

## Ownership

The resident agent is the only owner that may revoke an active peer lease. A UI or CLI authenticates to the local agent, requests an operation, and displays the bounded result. It never writes the trust store, closes the peer socket, releases input directly, or changes suppression itself.

The agent session registers its authenticated peer, runtime, write coordinator, source activation owner, connection interrupter, and trust revoker in one `SessionRegistry`. Registration exists only while that exact peer session is alive.

## Local authorization

The local transport uses the current process bearer credential stored under the protected product control directory and maps the authenticated current-user client to a `ManagementPrincipal`. Immediate lease operations require `LEASE_REVOKE`.

Authentication and authorization happen before request parsing reaches `SessionRegistry.Revoke`. An empty principal is unauthenticated. A principal without the capability is forbidden. The principal subject is never included in the operation result or aggregate metrics.

The Phase 0 `krasis-lab` executable does not expose this service and does not create management principals.

## Active target projection

The local API exposes a redacted active-control projection with:

```json
{
  "schemaVersion": "krasis.agent.active-control/v1",
  "state": "LOCAL|INBOUND_ACTIVE|OUTBOUND_ACTIVE|FAULT",
  "peerAlias": "user-selected alias or empty",
  "targetToken": "opaque process-scoped token or empty",
  "actions": ["REVOKE_LEASE", "DISCONNECT_PEER", "REVOKE_TRUST"]
}
```

`targetToken` resolves inside the agent to the authenticated certificate SHA-256 identity, certificate role, session ID, lease ID, and epoch observed in one atomic projection. It is not a credential and grants no authority without local authentication and `LEASE_REVOKE`, but it is still omitted from logs, diagnostics, shell history, and UI telemetry.

A token expires when the peer session unregisters, the lease changes, the agent restarts, or a bounded API expiry is reached. Resolving a token never falls back to alias, address, most-recent peer, or current lease.

The core application operation accepts the already-resolved `LeaseRevocationRequest`. Issue #13 owns token issuance and resolution at the transport boundary.

## Mutation operation

The transport-neutral operation name is `agent.control.revoke`.

Request:

```json
{
  "schemaVersion": "krasis.agent.control-revoke/v1",
  "requestId": "bounded caller-generated idempotency key",
  "targetToken": "opaque token from the active-control projection",
  "action": "REVOKE_LEASE|DISCONNECT_PEER|REVOKE_TRUST"
}
```

The adapter rejects unknown fields, trailing JSON, missing or oversized values, an expired token, an unsupported schema, and a request body above its fixed limit before calling the application operation.

Internal resolution produces:

```text
request ID
+ authenticated peer certificate SHA-256 and role
+ exact session ID, lease ID, and epoch
+ requested action
```

The operation is accepted only when the resolved target still equals the currently registered runtime identity. Token resolution and runtime verification are separate checks so a stale token cannot target a reconnect.

Response:

```json
{
  "schemaVersion": "krasis.agent.control-revoke-result/v1",
  "status": "COMPLETED|REJECTED|FAILED",
  "code": "stable_code",
  "replayed": false
}
```

The response contains no fingerprint, target token, session ID, lease ID, epoch, address, path, credential body, raw input, or internal error string.

## Actions

`REVOKE_LEASE` returns the exact active lease to `LOCAL` on this device and sends the exact peer revoke frame. The authenticated peer connection may remain available for a new explicit lease.

`DISCONNECT_PEER` performs the same cleanup and then interrupts the authenticated peer connection. Reconnect requires normal authentication and fresh lease negotiation.

`REVOKE_TRUST` performs local lease cleanup first, persists revocation of the authenticated peer fingerprint, sends the exact revoke frame, and interrupts the connection. A trust-store failure returns `trust_revocation_failed`; it never restores the already revoked lease.

## Idempotency and ordering

`requestId` is required. An exact duplicate while the first request is running waits for that request and receives the same status and code with `replayed=true`. Reusing the ID for different content returns `request_conflict`.

The in-process cache holds at most 64 records. New work is rejected with `request_capacity_exhausted` while every slot is in flight. Completed records may be evicted. Exact peer and lease verification remains the safety boundary after eviction.

Management executes through the peer session write coordinator. Input, heartbeat, lease control, return, local emergency release, and management therefore have one ordering owner. Whichever operation wins is committed; the loser observes the new runtime state and cannot revive or cancel another lease.

## CLI mapping

The product CLI uses the local API only. Its `trust list` and `trust revoke FINGERPRINT` commands are
offline trust-store maintenance and must reject an active peer; they are not substitutes for this exact-active
target-token contract. The commands below remain the planned active-control mapping.

```text
krasis control revoke --active
krasis peer disconnect <alias>
krasis peer revoke <alias>
```

For every command the CLI:

1. Authenticates to the local resident agent.
2. Reads one active-control projection.
3. Verifies that the requested alias, when supplied, equals the projection alias.
4. Keeps `targetToken` in memory and submits it with a fresh request ID.
5. Prints only status, stable code, action, and redacted alias.
6. Returns a nonzero stable exit code for rejected, failed, unauthenticated, forbidden, unavailable, malformed, or timed-out operations.

The CLI never accepts a fingerprint, session ID, lease ID, epoch, trust-store path, or peer address as a command-line argument. It does not retry a rejected stale target against a newly observed lease. A user repeats the command deliberately after reading the new projection.

## Stable application codes

The application codes are:

```text
completed
unauthenticated
forbidden
invalid_request
request_conflict
request_capacity_exhausted
no_active_session
peer_mismatch
lease_mismatch
trust_revocation_failed
local_cleanup_failed
peer_notification_failed
disconnect_failed
request_canceled
request_deadline_exceeded
internal_failure
```

Transport adapters may map these to HTTP, RPC, or process exit status, but the JSON `code` remains unchanged.

## Metrics and diagnostics

The authenticated local desktop read `GET /v1/handoff-stages` accepts no query parameters. Each of `boundary`, `exchange`, `capture`, `entry`, `first` and `dispatch` reports `count`, rounded `meanMicros`, nearest-rank `p95Micros` and `maxMicros` for up to 128 recent measurements from completed handoffs on this agent. A zero count means unavailable. The process-wide `applied` counter excludes rejected and drained actions. The desktop computes a temporary delta without retaining events. The existing `/v1/handoff-timings` response is unchanged.

The registry exports aggregate counts by stable code and a replay count. Metrics do not include principal, peer, target, lease, time series of user activity, address, path, or request body.

A support bundle may report that a management action failed with a stable code and release revision. It may not contain the operation target or enough timing and input detail to reconstruct user activity.

## Workspace migration preview

Authenticated POST `/v2/migration` accepts the [CLI operations](../cli/command-contract.md#workspace-migration-preview)
with `action`, `expectedRevision`, `operationId` and `plan`. Omit unused fields.
The response schema is `krasis.migration/v1`. Inspect `code` on HTTP 200.
The read-only action `pair-status` accepts no additional parameters. It
reports the local journal phase and staging revision with no operation ID
or plan digest. An unreadable decision returns `unavailable`. Prepared and
committed records fence legacy connection requests with `workspace_active`
in this build. There is no activation action on this endpoint.
For a committed pair, `pair-status` also reports `layoutRevision`,
optional `oldestLayoutRevision` and `layoutPending` when a decision is pending.
During or after device replacement, `pair-status` can include
`localKeyGeneration`, `remoteKeyGeneration` and `replacementState`.
The state is one of `replacement_pending`, `no_grants`,
`permissions_pending` or `permissions_reviewed`. These counters refer to
role keys, independently of app versions. The endpoint never returns
proofs or confirms a decision.
The read-only `layout-preview` action takes a positive `expectedRevision`
identifying a historical layout. It returns `previewRevision` and nonzero
counts for `unavailableDevices` and `unconfirmedDisplays` when applicable.
A missing or nonhistorical revision yields `stale`. Inspection does not
grant input or initiate restoration.
Malformed requests receive 400. An unsupported operations backend returns 404.
No response contains peer addresses, aliases, keys or screen coordinates.
The plan digest and operation ID are local correlation data. Avoid publishing them.

For a read-only `check`, the optional request header `X-Krasis-Compare-Routes: 1` enables an aggregate `comparison` response on g645. The fields are `routes` (comparisons attempted on valid documents), `mismatches` (routes that differed) and `invalid` (checks that could not run). Older agents may omit the object. Responses without the header and all staging operations retain their existing shape.

## Workspace readiness (1.10 preview)

Authenticated local `POST /v2/workspace/readiness` reads a snapshot without
initiating a connection or changing the journal. Pass a selected pairing
fingerprint as `peer` (64 lowercase hex digits) or omit it for local records
only. Query parameters and unknown fields are rejected. An unsupported
backend returns 404. Existing status projections 1–6 remain unchanged.

- `saved` describes this PC's transition record independently of the selected
  peer. Values are `none`, `staged`, `prepared`, `committed`, `layout`,
  `selection`, `applied`, `cancelled`, `retired`, `reserved`, `release`
  or `unknown`. A reservation on a running workspace is distinct from an
  outstanding release after the runner stops. `vote` indicates a saved
  leader vote. It does not prove unanimity or an active lease.
- `link` reports the local connection state for the selected peer.
  `localInput` and `peerInput` describe observed input capabilities or
  permission prompts. An empty string means unconfirmed. A revoked or
  unknown peer cannot supply readiness evidence.
- `lastSeenMillis` is the local Unix timestamp of the last observed peer
  response, or zero if unknown. `online` requires an observation within
  six seconds. Discard expired capability observations even if the last
  local session state was connected. These fields never authorize input.

## Workspace rollout reporting

Authenticated `POST /v1/update` with `action=INSPECT_PROGRESS` accepts
`X-Krasis-Workspace: 1`. Only this combination can return optional
`localWorkspace` and `peerWorkspace` objects. Omission means unknown.
Clients must tolerate an older agent returning neither field. No additional
status polling or changes to `REPORT_DESKTOP` are required.

- `mode` is the active input path (`LEGACY` or `V1`), `TRANSITION` during
  admission or reconnection, and `IDLE` when there is no running session.
- `ring` is the agent's admission cohort (`OFF`, `TEST`, `OPT_IN` or
  `VERIFIED`). It describes eligibility for review, never authorization.
- The pinned management exchange carries this pair under
  `features.workspaceV1`. Invalid values, missing reports, unknown platforms
  and observations older than six seconds provide no evidence of support.
  An agent instance change invalidates both displayed observations.

## Joint cutover preview

Authenticated local `POST /v2/workspace/cutover` requires a
`workspace_preview` agent. A regular agent returns 404. The endpoint accepts
the [local review](../cli/command-contract.md#joint-cutover-rehearsal) and
rejects unknown fields, query parameters and malformed values with 400.
It never accepts a network address. The initial call without `approval`
returns `code=review`, the local `edge` and an `approval` digest over the
local request. That digest detects edits. It is not a credential. The
authenticated caller owns the local consent step. Discarding this response
cancels without preparing a decision.

Repeat the same body with its local `approval` after explicit review.
Allow up to eight seconds for both agents to agree. Results are
`activated`, `withdrawn`, `layout_committed`, `blocked`, `peer_unconfirmed` or `replay`.
Only the first three confirm the requested operation locally. On an
uncertain response inspect both journals and retry the same request.
No network request can supply the other machine's local approval.
Do not log request bodies or confirmation digests.

The `layout` intent requires the [layout draft](../cli/command-contract.md#joint-layout-review).
Review returns the local edge and both spans in `overlap`. Approval binds
the local body and the joint decision digest. A successful edit or restore
advances the revision once. The same decision can be replayed. Use the
current revision and omit `layout` for input and withdrawal.

The additional `input` intent requires the exact committed pair
with reciprocal input grants and no unresolved decision. It has its own
review digest. `input_starting` acknowledges asynchronous local admission.
Each peer needs its own request. Observe connection status and peer input
permission state separately. Neither activation nor a previous session
authorizes native input after an agent restart.

During initial desktop activation, `files_pending`, `file_grant_mismatch`
and `clipboard_mismatch` stop the local review before a new prepare.
Finish or cancel pending work and explicitly review the matching file
grants and clipboard selection. These results do not grant consent.
Desktop transfers retain the existing local API request shapes.

## Multi-recipient file selection (g644)

The authenticated local `POST /v1/device-files` operation accepts `QUEUE_MULTI` with a `recipients` array of two to four distinct fingerprints and the existing file `paths` array. Single-peer fields, folder roots and job IDs are excluded. The agent checks every recipient before committing the plan and rechecks the current recipient at dispatch.

Clients requesting `X-Krasis-File-Recipients: 1` receive `queue.maxRecipients` and, for multi-recipient plans, `queue.others` containing the other destination IDs, peers and item summaries. Older readers receive only the current queue. Private source paths stay in the agent. Existing retry and removal operations use the individual job ID. Peer messages and checkpoint formats are unchanged.

## Pending transfer order

The existing authenticated device-files operation accepts `QUEUE_NEXT` with a
pending item ID and no peer or path, under the same input restrictions as
`QUEUE_REMOVE`. It makes that item the next pending file without moving active
or terminal items. It leaves a paused queue paused. Unknown or terminal IDs
return `stale_offer`. A preparation in flight returns `busy`. A persistence
failure returns `queue_unavailable`. No new peer transfer message is needed.


## Selected handoff destination

While the local coordinator owns an entered three-device workspace handoff,
the existing authenticated `POST /v1/input/switch` can choose a destination
by its exact trusted alias and fingerprint. No new request fields are
required. The current display must have exactly one confirmed route to the
requested peer and the physical source must have a direct input grant.
A choice is scoped to the current lease. Duplicate or ambiguous choices
cannot start a second stream. Success requires the new peer to acknowledge
entry. On an uncertain response refresh status before making a new choice.
The operation does not change the stored workspace default or approve
membership. Outside this mode the ordinary switch contract still applies.

### Local receive queue timing

Authenticated `GET /v1/input-wait` accepts no query parameters. It returns
`count`, `p95CapMicros` and `p99CapMicros` for input dequeues observed on
this agent since process start across peers. The read is non-destructive.
Control traffic is excluded. Atomic bucket snapshots are approximate during
concurrent updates. Positive values are inclusive upper bounds in microseconds
(250, 1000, 4000, 8000, 15000, 30000, 100000). Zero means no observations,
-1 means over 100 ms. No per-event data is retained. Older agents can lack
this optional read. Protocol 1 and the existing handoff responses are unchanged.
