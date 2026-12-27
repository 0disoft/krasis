# Resident agent local API

In g190, the peer management channel uses separate HTTP clients, workers, and server admission gates
for opening the app, polling its status, and transferring large payloads. Mutual TLS, current trust,
and input-control permissions are still checked. The loopback API's authentication and address exposure
are unchanged.

For app opening, `launch_accepted` means the asynchronous job was accepted. `launch_requested`
means the launch request succeeded. `window_ready` means the UI reported a verified window for the same
request. The UI reports readiness again after it is shown again or the agent instance changes. The
peer's `busy` is a final rejection. Local `query_busy` means the result could not yet be read because
of contention. Polling the same ID never resends the launch. A peer APPLYING reservation expires after
five minutes only for the same request ID and peer. Public-release reservations still use three minutes.

Optional `recovery`/`recoveryIncomplete` and `cleanup`/`cleanupIncomplete` fields in support
files contain receipts for automatic recovery and update-directory cleanup. On receipt of peer
diagnostics, revalidate and project only the timestamp, stable code, and generation or count of
deleted items. Discard invalid receipts and mark the result incomplete. Diagnostics do not include
executable paths, raw errors, or input contents.

- Status: Active contract
- Decision: `docs/adr/0036-resident-agent-and-local-api-ownership.md`
- Transport: IPv4 loopback HTTP with a protected bearer token for each process

## Discovery and authentication

The diagnostics counter `log_incomplete = 1` indicates a file-write failure or overflow of the log
queue. The log is local. The API response schema and persistent device trust format are unchanged.

The optional `x11_local_samples` counter reports completed ungrabbed source polls for the current
X11 session. It contains no pointer coordinates or input contents. It is absent outside that
session and does not indicate that input sharing or a control lease is active.

The agent writes the `krasis.local-api-endpoint/v1` endpoint to
`%LOCALAPPDATA%\Krasis\control\endpoint.json` and a 64-character lowercase hexadecimal token to
`auth-token`. Only the current user and `SYSTEM` may access these files. The agent deletes them when
it exits. The client validates both files and sends `Authorization: Bearer TOKEN`.

Only `127.0.0.1:1..65535` is allowed. Do not bind the API to the LAN or copy the token to the command
line, logs, reports, clipboard, environment, or UI.

## Endpoint

| Method | Path | Operation |
| --- | --- | --- |
| `GET` | `/v1/status` | identity fingerprint/generation, connection lifecycle state, redacted alias, allowed actions, secure screen change upon exit `stopReason: display_change`, selected input path `inputBackend` |
| `GET` | `/v1/runtime` | schema, protocol, agent generation, build revision, process instance nonce |
| `POST` | `/v1/upgrade-stop` | Idle-only termination using empty body and `If-Match` instance nonce |
| `POST` | `/v1/connect` | Start configured shared-core session runner |
| `POST` | `/v1/connection` | Saving or retrieving connection settings of trusted peers; Session start and detach |
| `POST` | `/v1/credential` | Role-specific local certificate public information lookup or explicit update specifying expected fingerprint |
| `POST` | `/v1/disconnect` | Retire the current connection and wait for input cleanup |
| `POST` | `/v1/pair` | `LISTEN`, `DIAL`, `STATUS`, `CONFIRM`, `CANCEL` product pairing workflow |
| `GET` | `/v1/diagnostics` | Aggregate counter and final state for each stable code |
| `POST` | `/v1/diagnostic-collection` | Collect diagnostics on both devices. START uses the trusted peer fingerprint, and STATUS uses the request ID |
| `POST` | `/v1/app-open` | Open last UI by trusted peer fingerprint START, STATUS by request ID |
| `GET` | `/v1/trust` | Fingerprint, alias, role, inbound capability and redacted projection of revoked status |
| `POST` | `/v1/trust/revoke` | Atomic local revocation of inactive trusted fingerprint |
| `GET` | `/v1/topology` | Connection status and non-revoked peer list; If there is no saved layout, `UNCONFIGURED` |
| `POST` | `/v1/safe-stop` | agent root cancellation request |

Disconnection with `maintenanceStop: true` retains the saved pairing. The optional lowercase SHA-256
`idleMaintenancePeer` is accepted only on this maintenance request. It binds an unattended pause to the
exact active peer. The agent requires recent idle evidence from both devices and obtains the local
input-admission gate before cancellation. An `idle_maintenance_busy` refusal leaves the session
unchanged. Unsupported agents reject the request, and update clients do not fall back to an ordinary
disconnect.

The optional `inputBackend` in g138 is the `PROTECTED` or `PORTABLE` actually selected by the runner.
Before ending a session or starting a new connection, it is `UNKNOWN`, and omission of the previous
agent's fields is also treated as unverifiable. This mark does not guarantee the success of service
installation, current lease preparation, or PIN input, and is not used to determine input authority. The
PIN·Administrator window limit of the portable path is displayed on the UI.

upgrade-stop checks the empty body and current instance nonce after authentication. Nonce mismatches are
rejected as 409. The optional `X-Krasis-Upgrade-Generation` and `X-Krasis-Upgrade-Build` are passed
together, and format errors are rejected as 400. During update application, the existing agent is
terminated only when the two values exactly match the generation of the received and verified job and
the 40-character build revision. During connection/pairing, the agent refuses to terminate within the
lock. This is a path dedicated to automatic replacement, separate from the general safe-stop. The runtime
schema is `krasis.agent.runtime/v1` and the existing status/result schema is not changed.

g109's `/v1/app-open` only accepts `{action: "START", peer: FINGERPRINT}` or
`{action: "STATUS", peer: FINGERPRINT, id: REQUEST_ID}`. It does not receive any path or execution
arguments. `/v1/app-open` in the management channel delivers the same request ID only to the registered
TLS counterpart. The recipient checks trust and inbound-control permissions on each request, verifies its
protected execution history and SHA-256, and then opens the UI in a normal user session. Starting from
g189, a request without an acceptance response ends with `peer_unresponsive` after 20 seconds and does not
revert the status to a late response. An accepted request checks window readiness from start to 1 minute.
Repeat requests are not executed repeatedly for 2 minutes. `launch_requested` only means a successful
execution request, and actual window preparation is classified as `window_ready`.

The mutation body schema excluding connection and upgrade-stop is `krasis.agent.operation/v1`, and the
result is `krasis.agent.operation-result/v1`. All bodies are strict JSON under 64KiB. `connect` only
allows an alias and optional exact fingerprint, and pair actions only allow alias/capability or
pairing ID/code required for the action. The trust revoke only allows one lowercase SHA-256 fingerprint.
Pair LISTEN/DIAL requires an alias, explicit inbound capability, and private/loopback `address`. CLI's
`--allow-inbound-control` and `--deny-inbound-control` convey `allowInboundControl: true` and `false`,
respectively. Only one of the two must be specified; false is different from omitting the field. The
server requests an explicit boolean as before, and upon re-confirmation, checks for exact matching with
the stored permissions. There are no new endpoints or schema changes. The scope of support for legacy
BEGIN does not change. STATUS/CANCEL receives only the pairing ID, and CONFIRM receives only the pairing
ID and 6 code. The optional `fingerprint` of LISTEN/DIAL is the lowercase SHA-256 fingerprint of the
existing peer for which the user has approved replacement. If you omit the fingerprint, it is a new
registration, and if you specify it, the existence, withdrawal, and role are checked when creating the
task and fixed to the task. The replacement target cannot be changed in CONFIRM. It refuses to create and
confirm tasks during an active input session, and re-checks the revocation status of existing fingerprints
upon final saving. The incorrect role is rejected as `replacement_role_mismatch`, the missing target is
rejected as `peer_not_found`, and the withdrawn target is rejected as `peer_already_revoked`. Store
inquiry failure is `FAILED/trust_store_unavailable` and is not automatically approved. The existing BEGIN
request is not supported by the default network adapter.

`status` and diagnostics do not return private key, certificate body, transport address, target token,
session·lease·epoch, raw input, path, and internal error. The active-lease exact revoke operation uses the
`docs/agent/management-contract.md` contract on this transport. Separately, `/v1/diagnostic-collection`
returns the paths of both saved files only to authenticated local CLIs. START exports the log of this PC
and makes a request of 1 minute to the authenticated party. STATUS returns `PENDING`, `RECEIVED`, and
`EXPIRED` paths only when the same fingerprint and 32 request ID match.

## Stable code

Add `pairing_commit_uncertain` to the existing `code` field in the pairing result (`status: FAILED`). This
means that although local final save was called, an error was returned and the persistent result could not
be confirmed. `pairing_failed`, `pairing_expired`, and `pairing_cancelled` mean the job did not call the local final save. They do not prove that there was no existing trust. `pairing_completed` only
guarantees local success. In every case, query the peer separately to learn whether its save succeeded. Do not add new JSON field·endpoint·wire message. STATUS does not change the results of
existing operations. After changing tasks or restarting the process, `pairing_not_found` is not evidence
of storage failure. The recovery procedure follows `docs/product/04-pairing-user-flow.md`.

The connection status is `LOCAL`, `CONNECTING`, `CONNECTED`, `RECONNECTING`, `DISCONNECTING`. Connected
does not work just by starting the runner. It is marked as CONNECTED only when there is a notification of
the shared supervisor's authenticated connection acquisition, and it does not mean that the input control
rights have been acquired. Waiting for retry and reconnection are RECONNECTING, and DISCONNECTING from
cancellation to completion of runner cleanup. Status and topology use the same status. The status sent
late by the previous runner is not applied to the new runner. Runner errors that have not been canceled
are recorded as `session_failed` instead of the original text. If you request a new connection to a
terminated agent, the result is `operation_cancelled`.

The current process owner's lifecycle codes are `ready`, `connect_started`, `already_active`,
`not_configured`, `no_active_session`, `disconnected`, `shutdown_timeout`, `session_stopped`,
`trust_revoked`, `active_session_requires_disconnect`, They are `peer_not_found`, `peer_already_revoked`,
`trust_store_busy`, and `safe_stop_requested`. The HTTP adapter itself returns `unauthenticated`,
`invalid_request`, `method_not_allowed`, `not_found`, and `internal_failure`. The product CLI maps this to
the exit taxonomy of `docs/cli/output-and-exit-codes.md`.

## Local certificate management

Authenticated `POST /v1/credential` accepts `schemaVersion: krasis.agent.credential/v1`,
`action: SHOW|RENEW`, and `role: LISTENER|CONNECTOR`. `expectedFingerprint` is required for RENEW, but is
not allowed for SHOW. Apply 64KiB strict JSON and existing bearer authentication.

The result includes the same schemaVersion, status, code, and `info` if successful. info only includes
fingerprint, role, notBefore, notAfter, and expired, and private key and certificate bytes are not
exposed. SHOW does not generate a certificate but also searches for expired certificates. If not, it is
`credential_not_found`. RENEW currently rejects `credential_changed` for fingerprint mismatch,
`active_session_requires_disconnect` for active sessions, and `pairing_already_active` during pairing.
Lock conflict is `FAILED/credential_store_busy`, damage/identity mismatch, etc. is
`FAILED/credential_unavailable`.

The success code is `credential_loaded` or `credential_renewed_repair_required`. The update only
atomically replaces the role's local TLS key/certificate and does not change the device identity, other
roles, or partner trust. If you lose the response and retry with the previous fingerprint, it may be
rejected, so check the current status with SHOW. Connection/pairing and updates are serialized to the same
agent lock. If only one side is updated, the unchanged counterpart is rechecked in both directions with
the regular LISTEN/DIAL, and only the side that has the changed counterpart's fingerprint is designated
for fingerprint replacement. Re-verification is successful only if the stored fingerprint, role, alias,
inbound authority, and certificate bytes are all the same and are currently valid. The success code is the
existing `pairing_completed`, and the revision and connection settings are maintained. If the final
reconfirmation call fails due to inconsistency, withdrawal, omission, or corruption, it terminates with
`FAILED/pairing_commit_uncertain`. This code does not mean that the trust has been saved; you should check
both status and persistent trust status. Automatic re-approval, policy changes, and automatic recovery
from partial failures are not performed.

## Connection settings

From g684 the desktop can request `SHOW_WORKSPACE_BOUNDARY` on the authenticated
`POST /v1/connection` endpoint with the existing connection schema, peer alias
and fingerprint. Like `SHOW_WORKSPACE_OVERLAP`, it reads the saved arrangement
without changing the profile. Only this action can return optional `boundary`
metadata. An older agent can still serve the previous layout actions.

- `reason` is one of `offline`, `busy`, `permission`, `direction`, `windows_wait`,
  `overlap`, `legacy`, `second_push`, or `prepared`. The last three pass the
  target observation check. Only `prepared` supports Windows continuation.
- For an online observation, `expires` is the local observation time plus six
  seconds in Unix milliseconds. A new read of the same observation does not
  extend its lifetime. Missing or expired evidence cannot establish readiness.
- This check sends no input or probe. It cannot confirm cursor coordinates,
  authorize a session or replace the checks performed during a live switch.

Product CLI provides `krasis connection set ALIAS IP:PORT LEFT|RIGHT` and `krasis connection show ALIAS`.
Both commands use the authenticated API of the running agent. `--json` outputs the results of
`krasis.agent.connection/v1` as is.

A request for `/v1/connection` receives `schemaVersion: krasis.agent.connection/v1`, `action: SET|SHOW`,
and `peerAlias`. SET requires `address` and `edge`, and SHOW does not allow both. Generation 5 to
`action: SET_EDGE` are also supported. Accepts `fingerprint`, LEFT/RIGHT and `edge`, but does not accept
`address`. Within the trust-store lock, only the boundary is stored by comparing the fingerprint and
preserving the existing address. SET_EDGE requires an existing normal connection profile, and like SET, it
is rejected during active sessions. Fingerprint is not allowed for SET/SHOW. From Generation 6,
`SET_REARM` receives `fingerprint` and `rearmDistance` (32, 64, 128) and bans address/edge. The
address/edge of the existing profile is preserved in the same storage lock and is rejected during an
active session. For other actions, rearmDistance other than 0 is not allowed. If there is no optional
rearmDistance in profile or 0, the existing default value 32 is applied. Profile/response with explicit
values stored may not be compatible with the previous strict-decoding agent/CLI, so update the
executable file together. The existing profile is read without separate migration, and the trust document
is not changed. The results include `status`, `code`, and, if successful, `profile` with the same
schemaVersion. The profile is `krasis.connection-profile/v1` and includes `fingerprint`, `address`, and
`edge`.

- If the partner's role is LISTENER, address is the address to connect to the partner. If the peer is a
  CONNECTOR, this is the address to be received locally.
- The edge is **the edge of this device that hands control to the peer**, not a location on the peer's screen.
- The address only allows private or loopback IPv4/IPv6 and 1~65535 ports. DNS, wildcard, public IP, and
  zone-qualified/link-local addresses are not supported at this stage.
- The alias should be interpreted as a single peer that has not been revoked. Storage is tied to the
  certificate fingerprint and does not transfer with alias changes.
- Apply current user/SYSTEM protection, trust-store lock, and atomic replacement to
  `%LOCALAPPDATA%\Krasis\trust\connection-FINGERPRINT.json`. There is no change to the existing trust.json
  format or input permissions.
- If the session is active, SET is rejected. Corrupted settings are not automatically overwritten, and
  settings from revoked peers cannot be used.
- Success codes are `connection_saved`, `connection_loaded`, rejection codes are
  `connection_not_configured`, `peer_not_found`, `peer_alias_ambiguous`, and
  `active_session_requires_disconnect`. The lock conflict is `FAILED/trust_store_busy`.

Saving settings does not mean pairing or starting a connection. The basic agent uses a network pairing
adapter and Windows shared-core runner. connect checks the settings and certificate first, and returns
`connection_not_configured` or `credential_unavailable` if missing or expired. Input sessions and pairing
cannot start at the same time. The input cleanup error during shutdown is `FAILED/session_failed` and is
not hidden by success. The screen layout projection of topology is still `UNCONFIGURED`. The LAN address
is exposed only to explicit configuration queries and is not added to status and diagnostics.

The pairing operation takes up to 2 minutes from start, and the TLS handshake takes up to 5 seconds, and
only one task is maintained at a time. STATUS The validity time is not extended by inquiry or confirmation
request. The 5 minute format of the existing wire v1 offer is maintained for compatibility, but the
shorter 2 minute is applied to the actual work deadline and final save inspection. `COMPLETED` in the task
result refers to the processing of the corresponding API request. Whether pairing is complete must be
determined by `code: pairing_completed`. Progress codes are `pairing_waiting`, `confirmation_required`,
`confirmation_submitted` and end codes are `pairing_completed`, `pairing_cancelled`, `pairing_failed`,
`pairing_expired`. A verification code error cancels the operation with `confirmation_rejected`. If you
submit an incorrect verification code, new LISTEN/DIAL from the same agent will be rejected as
`pairing_retry_later` for 30 seconds. Even if you change the alias or address, the restrictions will
remain and STATUS/CANCEL will not be blocked. The limitation is memory-based and is not a PIN
authentication defense that withstands agent restarts. Since remote storage is not atomically guaranteed,
both STATUS must be checked.

`PIN_LISTEN` only receives an alias and explicit inbound capability, and the agent generates a random PIN.
`PIN_DIAL` receives a private IPv4 address in the search results, invitation ID (`pairingId`), 6
placeholder `confirmationCode`, alias and capabilities. It is rejected if the caller specifies the LISTEN
PIN or puts the PIN in the legacy DIAL. The PIN is delivered to the UI only through the existing
authenticated loopback API, and only the PAKE message and key confirmation proof are sent to the LAN. Task
PIN uses existing exit codes `pin_waiting`, `pairing_registering`, and rejects manual CONFIRM. If you
check `pairing_completed` in STATUS, the existing device key authentication will be used. Existing SAS
operations other than PIN mode still require both user confirmations. When registering a new device, trust
is saved and connection settings are saved, and intermediate failures are reported as
`pairing_commit_uncertain`. Both stores are not atomic.

## Workspace status negotiation (g620)

An authenticated GET to `/v1/status?workspaceInput=N` selects a projection.
V1 reports workspace input. V2 adds capabilities, V3 placement, V4 overlap,
V5 presence and V6 input-switch progress. V7 adds optional `capturePhase`
while connected. `INPUT_RECOVERY` takes precedence over `DELAYED`. Omission
means no current indication or no support. These values confer no control
authority. V8 adds optional `activeFingerprint` (64 hexadecimal characters)
from the session or its prepared input runner. In LOCAL it identifies only
an expired input permission prompt, never a connected device. Standard
status and V1 through V7 retain their previous shapes.

The desktop snapshot forwards this field independently of the trust list.
A missing registration or conflicting owner blocks target changes until a
fresh observation resolves the conflict. Without the field only a unique
alias can identify a session. Connect and switch still require the selected
alias and fingerprint and retain their existing authorization checks.

For a recognized query the response header `X-Krasis-Workspace-Input`
acknowledges the selected version even if optional metadata is unavailable.
Zero indicates that the implementation lacks the requested projection.
Clients only try the next lower version on zero or a legacy headerless
success containing standard status alone. Authentication, transport, decode
and schema errors stop negotiation. An ordinary status read needs no header.

## Shelf offers (g627)

The authenticated clipboard endpoint adds four actions. `SHELF_OFFER` takes
`peer` and a local `shelfId` and snapshots one saved item in memory for up to
120 seconds. Success means queued, not delivered. `SHELF_OFFERS` takes no
arguments and returns optional `offers` entries with peer, id, kind and byte
size. `SHELF_ACCEPT` and `SHELF_DECLINE` take the peer and offer id in
`shelfId`. No action accepts inline data. Acceptance waits up to 25 seconds
and returns a value for local clipboard installation. Decline dismisses locally.

Only g627+ peers advertise optional `shelf` and `shelfWant` on the authenticated
status channel. The offer exposes a random id, kind and size. For an accepted
offer the connector fetches or posts the matching bytes on `/v1/shelf-item`
with `X-Krasis-Shelf-ID` over the pinned management connection. Limits are
64 KiB of UTF-8 text or 8 MiB of PNG with at most 8,388,608 pixels. Names,
folders and tags are never included. This does not grant continuous access.

## Clipboard delivery and one-time sharing (g622)

The authenticated clipboard endpoint accepts `SHARE_SHELF` with a selected
peer fingerprint and a 32-character lowercase hexadecimal `shelfId`.
The resident agent reads the saved item, checks trust and clipboard selection,
and queues it through the ordinary text or PNG path. This action accepts no
inline content or ACK. Success indicates queue admission only.

For g622 peers, the authenticated management status may carry a short-lived
`clipboardReceipt` for an incoming image. The sender matches this receipt to
its current transfer before projecting `PEER_RECEIVED`, `PEER_READY`, or
`FAILED` with `peer_apply_failed` in desktop clipboard status. No transfer ID
is returned in that projection. The existing transport status remains `SENT`.
The native ACK confirms clipboard installation, not a paste into an application.

### Desktop update observations (g623)

The existing update schema accepts two opt-in actions. REPORT_DESKTOP submits a validated desktop object (app generation, optional installed and candidate generations, channel and phase) to the local agent. INSPECT_PROGRESS requires a trusted, non-revoked peer fingerprint. It extends INSPECT_CHANNEL with optional localDesktop, peerDesktop and a local hold reason (INPUT, FILES or PEER). Legacy inspections retain their response shapes.

The workspace checks the agent instance again after inspection. A local report expires after 15 seconds. Peer metadata is exchanged only between g623+ agents over the authenticated management channel and expires after six seconds without a fresh peer observation. Neither input timings nor local hold reasons are sent to peers. No report grants permission, authorizes maintenance or triggers installation.

### Paired update observations (g686)

REPORT_RECOVERY is a display-only variant of REPORT_DESKTOP. Its peer must
match the connected session to receive credit. The id must match the current
local runtime instance. Ordinary reports clear the association. Only the
intended g686+ peer receives the optional updateReconnected flag alongside
fresh desktop metadata. The runtime id and session fingerprint stay local.

INSPECT_PROGRESS with X-Krasis-Update-Evidence set to 1 can return evidence
with localAt and peerAt (Unix milliseconds on the inspecting host, zero for
missing reports), localReconnected and peerReconnected. The normal desktop
expiry limits still apply. Older clients receive their existing shape.
The desktop checks the selected connection and both channel targets before
showing joint completion. These observations are transient and grant no authority.

## Extended file selection (g626)

POST /v1/device-files adds three opt-in actions. LIMITS takes a trusted peer fingerprint and reports extended or legacy. QUEUE_FOLDER takes that fingerprint, an absolute path to the selected folder and a bounded list of absolute file paths under it. BATCH_COPY takes the same arguments as BATCH_ACCEPT and requests a new folder with a generated name. The native picker binds its review to the selected peer and a one-use local token. Retry starts a new review of failed or expired paths.

The management feature deviceFileLarge requires generation 626 or later and both resume and batch support. Extended offers use the existing batch control route. A folder member carries a validated slash-separated relative folder alongside its base name. Its ID, folder, name, size and digest must match the reviewed manifest before acceptance. Absolute source paths stay local. File contents continue to use the separate chunk lane.

## Selected recipient retries (g685)

The authenticated `POST /v1/device-files` action `QUEUE_RETRY_SELECTED` takes
`retries` (unique item IDs, each pinned to a destination queue ID and peer
fingerprint via `{queue, peer, id}`) and `paths` from the native picker.
The renderer supplies only the targets and locale. The existing request
size limit applies. Up to 50 originals and four recipients are supported.

Only failed or expired non-folder items in an idle multi-recipient queue
are eligible. The agent checks peer authorization again, matches basenames
and known sizes using the single-item retry rules, and writes one replacement
queue before waking the sequential sender. A repeated basename within a
destination requires individual review. New item IDs and changed destination
IDs invalidate previous selections. Existing queue storage and wire offers
are unchanged.

The response may include `skipped`, keyed by original item ID. `ok` means
at least one retry was queued, not that the recipient has accepted it.
`retry_skipped` means no selection matched an eligible original or peer,
`stale_offer` indicates stale targets, and `queue_unavailable` indicates
that the edit could not be saved. Clients refresh the queue after an action
and never replay the request automatically. Existing `QUEUE_RETRY` and folder
review remain available independently.
