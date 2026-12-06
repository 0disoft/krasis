# CLI output and exit codes

## Linux session monitoring

`watch` runs continuously and does not emit periodic JSON results. A normal SIGINT or SIGTERM
cancellation returns exit code 0. Invalid use of `--control-dir` returns the usage code. Attempting
to start a second monitor returns the existing unsafe-state code. Reconnection uses the existing
local API responses and error codes unchanged.

## Installer results for pre-sign-in setup

`krasis-install --prepare-login PEER` and `--disable-login` return JSON
`schemaVersion:krasis.login-configuration-result/v1`, `code`, `state`, and `active:false`. `configured` is
the result of saving protected authorization settings and is not the result of executing or connecting
before the current login. Starting with g261, if the installed service has approved settings and observes
the physical console before logging in, it starts a limited connection worker. User name, SID, path,
private key, and original errors are not output.

| exit code | state | Meaning |
|---|---|---|
| 0 | configured | Protected settings saved and revalidated, service can be run from console before logging in |
| 0 | disabled | Remove settings/check for absence |
| 2 | invalid_arguments | Invalid argument, operation not executed |
| 3 | configuration_failed | Preparation/disarm operation failure |
| 5 | configuration_unconfirmed | Result/Verification/Close after change attempt not confirmed, automatic re-execution prohibited |
| 6 | Not applicable | JSON output failed, success cannot be confirmed |

## Product CLI

`app recovery-status --json` is `krasis.cli.recovery-status/v1`. `task` is `ENABLED|DISABLED|UNKNOWN`, and
`code` is `recorded|not_recorded|receipt_unavailable`. The last valid record is indicated by the time,
fixed code, and generation of `lastRun`. If it is `lastRun.historyIncomplete:true`, the previous recovery
record may have been damaged and some failure history may be missing. Damaged originals are kept locally
up to the most recent 4 and are not transmitted. The g195 record also includes `agentState` at the time of
inquiry. The status is `LOCAL|CONNECTED|CONNECTING|RECONNECTING|DISCONNECTING|FAULTED|UNKNOWN` and may not
be in the older version records. When `app ensure` observes `FAULTED`, it returns `agent_faulted` and exit
`7` and does not restart. `agent_present` is the existence of a process, and if ownership is confirmed
without a response, it is `agentState:UNKNOWN`. Since it is a record from the time of the last reservation
execution, it is distinguished from the current connection status. Failure to read receipt is exit `7`,
success is exit `0`. Task inquiry failure is maintained as `UNKNOWN`. `update_stage_cleanup` check of
`doctor` is `COMPLETED|FAILED|UNKNOWN` and does not change the existing input state or exit code simply by
failing to clean up.

`launch_accepted` in the g190 app opening result is task acceptance and is not the final result. Continue
searching for the same ID along with `launch_requested`. The peer's `busy` is a rejection result, and only
`query_busy`, which is a local query contention, is re-queried.

`app open` queries the same request for up to 70 seconds, with exit `0` only in `window_ready`.
`app open-status` also returns exit `7` to `pending`, `launch_accepted`, and `launch_requested`. The
waiting limit expiration is `window_unconfirmed` after confirmation of acceptance, and `outcome_unknown`
if acceptance is not confirmed. The limit expiration of the initial inquiry before the request is
`timeout`, the waiting cancellation is `canceled`, and both are exit `7`. Response loss/different request
ID/unknown response codes are also `outcome_unknown` and exit `7`. The received request ID is preserved.
Timeout and cancellation do not mean cancellation of the peer execution operation, and CLI will not
resend the execution request.

The schema of `app repair --json` is `krasis.cli.app-repair/v1`. Successes are `code:recovery_ready`,
`generation` and exit `0`. Missing bundle, verification failure, and CLI build mismatch are
`bundle_missing`, `bundle_invalid`, `bundle_version_mismatch` and exit `7`. Registration failure is
`registration_failed`, fixed `stage` and exit `7`. Path/original errors are not output. Invalid argument
`--control-dir` is rejected with exit `2` before changing the file.

From g121, `transfer` of `clipboard status ALIAS` contains only the ready, waiting, transmission,
reception, and application status of file sharing and a limited failure code, bytes/total. `SENT` is
confirmation of receipt of the other process, and `APPLIED` is confirmation of ACK after applying the
native clipboard of this PC. It does not mean that the actual pasting was successful in the peer's file explorer. Preparation failures include `size_limit`, `item_limit`, `clipboard_changed`, `prepare_failed`;
Receiving/applying/expiring are `receive_failed`, `apply_failed`, `expired`, `apply_expired`. File name,
path, content, and native error text are not included in the renderer or transmission status.

The human output is a short text describing the status and safe recovery actions. `--json` outputs the
next versioned object returned by the local API to stdout.

`krasis-cli help --json` outputs the offline command list `krasis.cli.help/v1`. `requiresAgent` of each
item indicates whether an agent is required for execution, and `changesState` indicates whether the state
can be changed in any of local files, agents, or external devices. It does not guarantee permissions or
connection status before execution.

`krasis-cli version` outputs generation/build of CLI itself even without an agent. If there is an
accessible agent, the generation/build/protocol of the running agent is also displayed. JSON is
`krasis.cli.version/v1`. `krasis-cli doctor` checks the agent protocol and connection status, and JSON is
`krasis.cli.doctor/v1`. If the connection is disconnected, exit `7`. If the protocol is different, exit
`6`. From g119, existing fields are maintained and `code`, CLI/agent build, `ui`, `launchRecord`,
`installedAgent`, `service`, `agentLocation`, `protectedInput`, `checks`, `nextActions` are added. Check
the image hash of the execution history, UI/agent image of the same session, protected installation file,
service status, and fixed execution settings as read-only. Path, command line, token, native error text is
not included in the results. Even if the generation is the same, if the build is different, there is a
version mismatch. The inquiry failure is `UNKNOWN` and does not change to normal. Verification failure,
version mismatch, stopped/preparing installation service, and unverifiable items are exit `7`. Even if
there is no agent, structured JSON is output. Unavailable is exit `4`, authentication failure is exit `5`,
local API transport/protocol error is exit `6`. General portable input and non-installed services are
displayed as supported separately, and `protectedInput: CONFIGURED` means that the expected installation
and execution paths match. The current input lease or PIN control does not prove success. doctor does not
start apps/services or change permissions, files, or connections, and `nextActions` is a guide that is not
executed. The JSON of the two commands is a CLI projection that combines several facts and is
distinguished from the single local API response projection below.

Starting from g125, the UI process of the same session is observed, but if the execution record is missing
or inconsistent, it is `ui.state:RUNNING_UNVERIFIED`. Process execution and record verification are
separated, and UI generation is non-speculative. Search failed/multiple image paths continue to be
`UNKNOWN`. `nextActions` contains the same recovery code only once. This diagnosis does not guarantee
whether the window will display or respond.

`krasis-cli diagnostics export` stores refined support files without an agent. JSON
`krasis.cli.diagnostics-export/v1` absolutely includes `path` only when it is `code: saved`. The save
failure is `code: save_failed`, exit `1`, and no internal path or cause is output.

`diagnostics send ALIAS` allows the agent to cleanse new diagnostic files and queue them for transmission
to a trusted party only once. `queued` has not been received. If a diagnostic transmission is already
queued, no new request is sent. If the response is lost, `outcome_unknown` and exit `7` are returned and
automatic retransmission is not performed. The file path returned by the agent is not output.
`diagnostics status` only shows the agent's **Most recent** diagnostic transmission status and
does not confirm reception from a specific counterpart. The JSON of both commands is
`krasis.cli.diagnostic-transfer/v1`.

`diagnostics collect ALIAS` saves new files on this PC and files newly created by the peer with their logs
on this PC. `saved` and exit `0` of JSON `krasis.cli.diagnostics-collection/v1` are returned only when
both `localPath` and `peerPath` are confirmed. `pending` is not complete and is exit `7`. Search
`diagnostics collect-status ALIAS ID` with `id`. Remote requests are not sent except to authenticated
devices, and START is not automatically re-executed when a response is lost. From g198, the collection
results are stored in `support-request-<id>-local.json` and
`support-request-<id>-peer-<fingerprint>.json`. The following general export/collection does not replace
files in existing requests. Retransmission of the same request also retains the original file. For general
export and transmission, the existing `support-latest.json` and `support-peer-<fingerprint>.json` are
used. Files per request are limited to a maximum of 32 requests and a total of 128 MiB. When securing
capacity, local and peer files of old requests are cleaned up together. Stored requests and requests
within the most recent 2 minutes are maintained, and if the limit is reached with just these files, new
collections are returned as failures. In this case, CLI returns `storage_limit`, Korean `message`, exit
`7`. It distinguishes `save_failed` from limit exceedance and disk/permission issues and does not
automatically re-request. Pruning a pair of diagnostic files is recorded in protected `request-prune-<id>.pending`.
If an intermediate deletion fails, the next new collection will clean up any remaining files, clearing the
history only after completion. From g201, if the reception confirmation response is lost, a success
response is sent again for retransmission of the same destination, request ID, transmission ID, and
contents already stored. Do not save the file again or process it as a new request. Confirmation records
are kept in the agent memory for up to 32 times and 2 minutes, and disappear when restarted. If the
content/identifier is different or the peer's permissions have been revoked, the success response is not
reused.

Starting with g128, `diagnostics wait ALIAS ID [--timeout DURATION]` waits until both files of an existing
collection request are confirmed. The default is 2 minutes, and the allowable range is 1 second to 10
minutes. The JSON is the same as `krasis.cli.diagnostics-collection/v1`, and only when the two paths with
`RECEIVED` are confirmed is `code:saved`, exit `0`. Failure/expiration is `not_received`, response ID
mismatch is `request_changed`, agent replacement is `agent_changed`, timeout/cancellation is
`timeout`·`canceled`, and inquiry response loss is `outcome_unknown` and exit `7`. Do not restart the
request or cancel collection/transmission. `collect-status` also matches the response ID and does not
return the path of other tasks.

`krasis-cli update status` inquires the local transmission status, and `update status ALIAS` inquires the
observed version, update reception permission, and current transmission status of the trusted party. If
the relative information is old, the version is displayed as `peerState: STALE` or `UNKNOWN` without
guessing the version. The relative state JSON is `krasis.cli.update-status/v1`. `update send ALIAS` only
uses the `BUILD.json` bundle distributed with the CLI executable file, and for pre-g75 partners, select
the g75 conversion bundle from the same distribution root. Separate path designation is not supported. The
successful result, `queued`, is only **Start transfer** and the installation is not complete. If a
response is not received, check with `update status` instead of automatically retrying to avoid duplicate
transmission.

`krasis-cli update wait ALIAS ID [--timeout 2m] --json` waits for the completion of application of one
transmission task corresponding to `status.id` of the `send` result. The default is 2 minutes, and the
allowable range is 1 second to 10 minutes. The JSON is `krasis.cli.update-wait/v1` and includes `code`,
`transferState`, destination generation/revision, and send bytes/total. The only `UPDATED` observed as the
correct build in the management channel where the counterpart is authenticated is `code:updated`, exit
`0`. `DELIVERED` is not complete. Failure, timeout, cancellation, agent replacement, task ID/partner
replacement, response loss is exit `7`. timeout does not mean canceling the update, and does not
automatically resend after confirmation failure. This command is read-only.

Even during the initial trust/runtime inquiry, the caller's cancellation/waiting limit expiration returns
`canceled`, `timeout` JSON, and exit `7`, respectively. This state also does not confirm application of
the peer or cancel transmission.

Check cancellation and original due date before and after runtime/status inquiry of completed observation.
A `UPDATED` response that arrives on time or after the deadline is not confirmed as success and returns
`timeout`, exit `7`. In cases where the inquiry is canceled, it is also `canceled`, exit `7`, and no new
transmission or additional status inquiry begins.

`krasis-cli update allow ALIAS` and `update deny ALIAS` change **Permission for that person to send
updates to this PC**. The receiving permissions of the other PC are not changed. If the desired state is
already present, the request is not sent again, and the response status of the same agent is checked after
the change. If the response is lost or the agent changes, do not run it repeatedly and check with
`update status ALIAS`. JSON is `krasis.cli.update-permission/v1` and returns `receiveAllowed` only when
confirmed.

`krasis-cli update verify` inspects 7 files in the same folder as CLI without an agent using the same
verification rules as transmission. It does not accept other paths and does not output detailed paths for
file/signature errors. The JSON is `krasis.cli.update-verify/v1` and returns the generation/build/bundle
size on success.

`krasis-cli clipboard status|on|off ALIAS` queries or changes the sharing status of trusted devices. `on`
can share the text, images, files and folders you copy to the other device, so you must run it explicitly.
The current status is determined by reading the agent's update status, and is checked by reading again
even after changing the settings. If you already want it, don't request it again. If another device is
sharing, do not inadvertently turn it off or change it, but reject it with exit `7`. JSON
`krasis.cli.clipboard/v1` has no shared contents or file paths.

- `krasis.agent.status/v1`
- `krasis.agent.diagnostics/v1`
- `krasis.agent.trust/v1`
- `krasis.agent.topology/v1`
- The mutation is `krasis.agent.operation-result/v1`

JSON decoder rejects responses exceeding 1 MiB, unknown fields, trailing values, and unexpected schema
versions. It does not output token, endpoint, control directory, HTTP body, username, or raw input to
stderr.

| Code | Meaning |
| --- | --- |
| `0` | completed successfully |
| `1` | Unclassified internal failure |
| `2` | Error using command/option/config |
| `3` | Rejected due to current product policy or unconfigured feature |
| `4` | resident agent is not running or cannot connect to endpoint |
| `5` | Local credential corruption or authentication failure |
| `6` | transport, HTTP or schema compatibility failure |
| `7` | Safety state conflict, such as already connected, no active session, unknown/revoked peer, timeout, etc |

`REJECTED` or `FAILED` in operation JSON also remain in stdout as parsable results and are distinguished
from success by the exit code. agent unavailable does not automatically start the agent or assume a stale
endpoint.

## Phase 0 `krasis-lab`

- Status: Experimental
- Repository Type: cli-tool
- Implementation criteria: `internal/labcli/run.go`, `internal/lab/model.go`

## Exit code

| Code | Meaning |
| --- | --- |
| `0` | Command completion or normal cancellation requested by user |
| `1` | Windows API, hook, message loop or output runtime error |
| `2` | Unknown command, flag, device alias, incorrect duration, or unusable output path |
| `3` | Not supported by current operating system or platform |

## Error output

Errors are output as `stderr`.

- `runtime_error:`: Failure during execution
- `unsupported:`: Unsupported platform or capability
- Incorrect usage: reasons and usage of the command

The error message must not contain raw input, user name, window title, or environment variable values.

## `diagnose --json`

- schema: `krasis.lab.diagnose/v1`
- Output: single JSON object

Field set:

- `os`, `architecture`
- `windows.major`, `windows.minor`, `windows.build`
- `process.sessionId`, `process.elevated`
- `display.monitorCount`, virtual screen border, mouse button information
- `capabilities.lowLevelKeyboardHook`
- `capabilities.lowLevelMouseHook`
- `capabilities.rawInput`
- `capabilities.sendInput`

## `capture --json`

- schema: `krasis.lab.capture/v1`
- Output: Cumulative snapshot JSON Lines

Allowed fields:

- `elapsedMillis`
- Cumulative number of physical/injected down/up/other on keyboard
- Cumulative number of physical/injected move/button/wheel/other of mouse

Prohibited fields:

- virtual key and scan code
- Input text and key name
- pointer coordinates
- window handle, title and process name
- User or device identifier

## `selftest-inject --json`

- schema: `krasis.lab.selftest-inject/v1`
- Output: single JSON object

Field:

- `passed`: Overall judgment
- `sent`: Number of selftest events accepted by `SendInput`
- `observed`: Number of injected events confirmed from hook to marker
- `injectedMoves`: Total number of injected mouse moves observed by the hook, regardless of whether they
  are marked or not.
- `physicalMoves`: Actual number of physical pointer moves overlapped in the selftest section
- `pointerRestored`: Whether the cursor position matches before and after execution
- `failureCode`: Reliable classification of failed cases

Failure classification:

- `send_input_failed`
- `send_input_incomplete`
- `injected_events_not_observed`
- `physical_input_interference`
- `pointer_position_changed`

`passed=false` is exit `1` even if JSON is output normally. UIPI blocking may not be clearly distinguished
from `SendInput` return or `GetLastError` alone, so it is not treated as a separate success.

## `probe`

- schema: `krasis.lab.probe/v1`
- Output: single JSON file specified as `--output`
- stdout: Collection instructions and generated report path

Field:

- `deviceAlias`: One of `H-A`, `H-B`, `S-A`, `S-B`
- `collectedAt`: UTC collection time
- `buildRevision`, `buildModified`: Go VCS build information of executable binary
- `requestedDurationMillis`: Requested capture duration
- `completed`, `failureCode`: Full completion and failure stage
- `diagnostics`: `krasis.lab.diagnose/v1` result
- `capture`: Last `krasis.lab.capture/v1` cumulative snapshot
- `selfTest`: `krasis.lab.selftest-inject/v1` result

Top Failure Categories:

- `diagnose_failed`
- `capture_failed`
- `capture_missing`
- `probe_canceled`
- `selftest_failed`

The partial report with `completed=false` is also valid evidence used for cause analysis. A successful
capture can be included after a selftest failure. If you use the same output path again, existing evidence
will be preserved and it will fail.

## `stress-selftest --json`

- schema: `krasis.lab.stress-selftest/v1`
- Output: single JSON object

Includes `attempts`, `passedAttempts`, `interferenceAttempts`, `elapsedMillis`, `completed` and the last
selftest results. Physical input interference attempts are excluded from the pass count. Preserves the
first attempt and failure code of the actual defect.

## `probe-check --json`

- schema: `krasis.lab.probe-check/v1`
- Output: single JSON object

Outputs total `valid`, `comparable` of two or more inputs, stable issue code, and summary for each file.
The file display is basename and does not copy the original JSON contents or the entire local path.

## `guided-probe`

- schema: `krasis.lab.guided-probe/v1`
- Output: single JSON file specified as `--output`

Includes common build and diagnostics information, `stageDurationMillis`, selftest results and three
stages. Each stage has only a name, pass status, stable failure code array, and aggregate capture
snapshot.

guided stage failure code:

- `keyboard_down_not_observed`
- `keyboard_up_not_observed`
- `pointer_move_not_observed`
- `wheel_not_observed`
- `mouse_button_down_not_observed`
- `mouse_button_up_not_observed`

A high level of `guided_input_incomplete` means that one or more stages did not observe the required event
type.

## `pointer-shadow`

- schema: `krasis.lab.pointer-shadow/v1`
- Output: single JSON file specified as `--output`

The only information allowed is device alias, edge, build and duration, general diagnostics, raw input and
aggregate count of hooks. It does not include coordinates, individual deltas, chronological trajectory,
device name, key and window information.

stable failure code:

- `raw_relative_not_observed`
- `hook_physical_move_not_observed`
- `injected_pointer_interference`
- `edge_not_observed`
- `raw_outward_at_edge_not_observed`
- `legacy_edge_loss_not_observed`
- `pointer_shadow_canceled`
- `pointer_shadow_capture_failed`

`signature` has `rawOutwardAtEdge`, `legacyXUnchangedAtEdge`, `legacyOutwardDeficit` and finally
`observed`. If the capture runtime ends normally, it is `completed=true`. If all characterization evidence
is present, `passed=true` and exit `0`. If evidence is lacking, a partial report is preserved and exit
`1`.

## `wheel-surface`

- schema: `krasis.lab.wheel-surface/v1`
- Output: A single non-replaceable JSON file specified as `--output`.

Allowed information includes equipment·build·duration·diagnostics, hook's physical move/button and
physical/synthesized vertical/horizontal wheel count, Raw Input's
total·zero-device·tagged-injected·vertical/horizontal wheel packet count and signed delta total·magnitude,
and sentinel's There are only `requested`/`inserted`/`observed`/`swallowed`. Coordinates, individual
delta·trajectory, device·window·process identity, and network·session·certificate information are
prohibited.

Normal bounded execution requires two pairs of tagged relative pointer moves `+1/-1` sentinels for start
and end, that is, `requested=inserted=observed=swallowed=4`. Since
`MOUSEEVENTF_MOVE|MOUSEEVENTF_MOVE_NOCOALESCE` is used and the hook swallows only the tagged
`WM_MOUSEMOVE`, it does not create a Raw Input wheel count. Without a hook, the cursor can move instantly,
and even if the pair net sum is 0, it is not guaranteed to be completely harmless.

`signature` preserves hook health, physical interaction, individual observation of the
physical/synthesized hook wheel, and observation of the combined `hookWheelObserved`, raw wheel.
`observedPath` determines `HOOK_AND_RAW`, `HOOK_ONLY`, `RAW_ONLY`, and `NEITHER` depending on whether this
sum is hooked or not. Physical wheel observation is not a pass gate. If there is at least one of sentinel
health, non-sentinel physical move, or physical button down/up, `NEITHER` is also a valid diagnosis result
of `passed=true`.

stable failure code:

- `diagnose_failed`
- `wheel_surface_canceled`
- `wheel_surface_capture_failed`
- `sentinel_not_requested`
- `sentinel_insertion_incomplete`
- `sentinel_not_observed`
- `sentinel_not_swallowed`
- `physical_interaction_not_observed`

Even if it fails, possible aggregate observations are saved in a new output and terminated with exit `1`.
An incorrect alias/duration/output is exit `2` without a report, and a non-Windows platform is exit `3`.

## `touchpad-surface`

- schema: `krasis.lab.touchpad-surface/v1`
- Output: A single non-replaceable JSON file specified as `--output`.

The only information allowed is equipment·build·duration·diagnostics, API availability/registration,
window creation·foreground observation·activation/deactivation count, count by pointer message type,
pointer type query success/failure, `PT_TOUCHPAD`/other aggregate count, and legacy vertical/horizontal
wheel count. Pointer ID, coordinates, delta, timestamp, device path, window handle·title and raw message
are prohibited.

`signature.observedPath` is one of `POINTER_AND_LEGACY`, `POINTER_ONLY`, `LEGACY_ONLY`, and `NEITHER`. The
legacy wheel does not prove the cause of the device or `DefWindowProc` conversion. `passed=true` requires
API and window registration, foreground maintenance, `PT_TOUCHPAD` pointer observation, and duration
completion.

stable failure code:

- `diagnose_failed`
- `touchpad_api_unsupported`
- `touchpad_surface_canceled`
- `touchpad_surface_capture_failed`
- `touchpad_api_unavailable`
- `touchpad_window_not_registered`
- `touchpad_window_not_created`
- `touchpad_window_not_activated`
- `touchpad_window_foreground_lost`
- `touchpad_pointer_not_observed`
- `touchpad_pointer_type_unresolved`
- `touchpad_surface_closed_early`

Preserves possible aggregate observations in the new output, even if they fail or are unsupported.
runtime/evidence failure is exit `1`, incorrect alias·duration·output is exit `2` without report, and API
not supported is exit `3`.

## `peer-probe`

- schema: `krasis.lab.peer-probe/v1`
- Output: A single JSON file designated by each device as `--output`

Allowed fields:

- `role`: `listen` or `connect`
- `deviceAlias`, `collectedAt`, `buildRevision`, `buildModified`
- `completed`, `failureCode`
- `authenticated`, `tlsVersion`, `alpn`
- `sessionsCompleted`, `leaseRoundTrips`, `inputFramesChecked`, `freshIdentities`

Prohibited fields:

- local or remote network address
- certificate, private key and certificate fingerprint
- session ID, epoch and lease ID
- pointer coordinates, key or button value

Normal completion means that two new connections authenticated with TLS 1.3 mTLS and `krasis/1` ALPN have
completed the lease grant/commit, input envelope, and revoke round trip, respectively. If the certificate
load, listen/connect, authentication or session steps fail, the partial report is saved and exit `1`.

## `peer-credentials`

- schema: `krasis.lab.peer-credentials/v3` of root `manifest.json`
- Output: `manifest.json`, `listener/`, `connector/` in new directory; In each role directory, there are
  `ca.pem`, `identity.pem`, `identity-key.pem`, and relative public certificate `peer.pem`.
- stdout: bundle directory, expiration time, copy warning by role

Manifest allowed fields:

- `createdAt`, `expiresAt`, `serverName`
- `listenerDirectory`, `connectorDirectory`
- `listenerPeerCertificate`, `connectorPeerCertificate`

The private key or certificate body is not output to manifest or stdout. If the output directory already
exists, the server name is incorrect, or credential creation fails, exit `1`, and the newly created
incomplete directory is removed.

## `peer-credentials-protect`

- Success: exit `0`, one line of protected role directory path
- Invalid argument: exit `2`, output usage to stderr
- reparse point, non-regular private key, DACL apply or verification failed: exit `1`

The private key, certificate body, and SID or DACL full text are not output to stdout and stderr.

## `trust`

- schema: `krasis.trust-store/v1` of `trust.json`
- Import success: exit `0`, alias, role, fingerprint and inbound capability
- list success: exit `0`, text is revision·updated time·peer record; `--json` is a strict store document
- revoke successful: exit `0`, discarded alias and fingerprint
- Invalid argument: exit `2`
- No store·Corruption·schema mismatch·DACL mismatch·lock contention·duplicate import·unknown
  fingerprint·repeated revoke: exit `1`

The store record fields are `fingerprint`, `role`, `alias`, `allowInboundControl`, `createdAt`, and
optionally `revokedAt`. The root has `schemaVersion`, monotonically increasing `revision`, `updatedAt`,
`peers`. The certificate body, private key, address, and operational session identifier are not stored or
printed.

## `agent-session`

- schema: `krasis.lab.agent-session/v21`
- Output: single JSON file specified as `--output`

Field:

- `deviceAlias`, `role`, `edge`, `collectedAt`, build information, requested duration, heartbeat interval
  and peer timeout
- `completed`, `passed`, `stopReason`, `failureCode`
- Lifecycle monitor startup/normal shutdown, whether normalized terminal events and explicit rearm are
  required
- Whether or not crash guard is started and whether it is terminated normally by releasing the remaining
  tokens
- guard report basename for strict verification in the same directory
- Supervisor's final state, number of actives, number of acquire/session failures and emergency stops
- `failureCounts` for each triple, such as the stable `firstFailure` triple, which indicates the
  supervisor's first session failure. Triples cannot be duplicated and the count sum must equal
  `sessionFailures`.
- Number of successful heartbeat transmissions and receptions, number of receive gap samples within the
  same session and maximum gap millisecond
- The accumulated number of queued boundary intents of the source and successfully transmitted key/button
  down/up, pointer move, and wheel
- Original `hookObserved`, `synthesizedObserved`, `mapped`, `queueAccepted`, `queueRejected`,
  `rejectedInactive`, `rejectedInvalid`, `rejectedOverflow`, `sent` of `sourcePipeline.wheel`
- `rawObserved` counting non-zero raw vertical/horizontal wheel axis without a valid tag in the same
  active source session, `activeHookMoves` and `activeHookButtons` counting physical hook move/button
  callback without tag
- `windowObserved`, capture activation/deactivation and `focusRestoreSkipped`, `focusRestored`, and
  `focusRestoreFailed` counting the legacy wheels of the active touchpad-capable capture window
- After the first foreground conversion failure, there is `foregroundFallbackAttempted` in the bounded
  fallback and `foregroundFallbackSucceeded`, `foregroundFallbackAttachFailed`,
  `foregroundFallbackDetachFailed`, `foregroundFallbackApiRejected`, and
  `foregroundFallbackVerificationLost`, which are exactly one outcome.
- After the first saved-focus restoration failure, there is `focusRestoreFallbackAttempted` in the bounded
  fallback and `focusRestoreFallbackSucceeded`, `focusRestoreFallbackAttachFailed`,
  `focusRestoreFallbackDetachFailed`, `focusRestoreFallbackApiRejected`, and
  `focusRestoreFallbackVerificationLost`, which are exactly one outcome.
- Total capture activation failure divided by cause: `captureActivationSetupFailed`,
  `captureActivationApiRejected`, `captureActivationVerificationLost`
- Total of focus restoration failures divided by cause: `focusRestoreApiRejected`,
  `focusRestoreVerificationLost`. The sum of the two values must equal `focusRestoreFailed`.
- `postHideFocusAttempted`, which counts the results of hiding the capture window after failing to restore
  accurate focus, and `postHideFocusRecovered`, `postHideFocusUnavailable`, and
  `postHideFocusCaptureRetained`, which are exactly one outcome.
- queued, admitted, not-ready drop of `controlFlow.boundary`, admission failure with `blockedLocalMenu`,
  `blockedLocalInteraction`, `blockedMouseCapture`, `blockedPressedInput`, `blockedMoveSize`
- `controlFlow.outbound` request write, grant receive/apply, source session/capture activation,
  commit/abort write and revoke receive step by step success/failure/outcome-unknown aggregate
- request receive of `controlFlow.inbound`, return arm, `entryPrepareAttempted`, successful
  `entryPrepared`, grant write, commit/abort receive, entry commit/rollback attempt and revoke write
  aggregate
- Local connection interrupt of `controlFlow.transport` and subsequent peer read wake-up aggregate
- Destination entry, key/button down/up, pointer move, wheel and return arm cumulative number
- `notApplied`, `partiallyApplied`, `outcomeUnknown`, `unclassified` cumulative count of input injection
  failures
- Cumulative count of `attempted`, `restored`, `notRestored`, `failed` in cursor rollback

stable failure code:

- `diagnose_failed`
- `multiple_monitors_unsupported`
- `credential_load_failed`
- `credential_lifetime_insufficient`
- `trust_store_load_failed`
- `trust_policy_failed`
- `tls_config_failed`
- `listen_failed`
- `dial_config_failed`
- `crash_guard_executable_failed`
- `crash_guard_start_failed`
- `crash_guard_stopped`
- `return_boundary_config_failed`
- `crash_guard_shutdown_failed`
- `connection_source_shutdown_failed`
- `lifecycle_monitor_start_failed`
- `lifecycle_monitor_stopped`
- `lifecycle_monitor_shutdown_failed`
- `lifecycle_source_ownership_failed`
- `lifecycle_guard_ownership_failed`
- `lifecycle_suspend`
- `lifecycle_resume`
- `lifecycle_session_lock`
- `lifecycle_session_disconnect`
- `lifecycle_logoff`
- `lifecycle_shutdown`
- `lifecycle_display_change`
- `agent_session_failed`
- `stop_file_monitor_failed`
- `no_authenticated_session`
- `no_input_activity_observed`
- `insufficient_liveness_evidence`
- `unsafe_liveness_gap`
- `input_injection_failure_observed`
- `invalid_cursor_rollback_evidence`
- `cursor_rollback_failed`
- `invalid_destination_input_evidence`
- `invalid_source_pipeline_evidence`
- `invalid_control_flow_evidence`
- `invalid_failure_evidence`
- `control_flow_failure_observed`
- `boundary_not_ready_drop_observed`
- `raw_wheel_observed_without_forwarding`
- `window_wheel_observed_without_forwarding`

`stopReason` is one of `duration_elapsed`, `canceled`, `emergency_release`, `lifecycle_transition`, and
`failure`. A lifecycle transition requires explicit rearming after cleanup, so it exits with `1` and does
not constitute pair evidence. Emergency release exits with `0`, which does not mean the evidence passed.
Raw runtime errors may include addresses or input information. Do not copy those errors to the terminal.
Record only stable failure codes and redacted reports. The failure triple allows only source/capture
activation, outbound state transition, semantic request/grant/commit/abort/revoke write, read after local
interrupt, remote EOF, truncated frame, general I/O, heartbeat timeout, and the existing runtime component
fallback. Do not record raw error strings or connection or session identifiers. `controlFlow` aggregates
each stage and is not a per-generation trace. A queued boundary intent is classified as admitted,
not-ready drop, local menu block, local interaction block, or admission failure. Totals for admitted
requests, grant application, source/capture activation, commit/abort write, inbound entry preparation
attempts, and commit/rollback must be consistent with existing source/destination evidence. A stage
failure or not-ready drop does not count as clean pair evidence even when its counter is valid. Record a
separate stable failure code. `blockedLocalMenu` and `blockedLocalInteraction` are safety blocks before a
request and do not in themselves fail the report. `blockedLocalInteraction` must equal the sum of mouse
capture, held input, and move/size subtypes. When selecting the representative `failureCode`, a
structurally valid stage failure takes precedence over insufficient liveness. Wheel evidence counters are
independent aggregates. They do not represent Raw/hook/window correlation for the same OS event or require
exact equality among counters. `rawObserved` is diagnostic evidence only and does not own Raw Input
suppression, mapping, or sending. During outbound control, the capture window's legacy wheel events own
the active payload. An incomplete capture lifecycle or focus classification, or a mismatch between focus
failure totals, causes, and post-hide outcomes, is `invalid_source_pipeline_evidence`.
`focusRestoreApiRejected` means `SetForegroundWindow` rejected the call. `focusRestoreVerificationLost`
means the saved foreground owner could not be verified immediately after the call succeeded. In capture
activation, the corresponding fields cover API rejection or lost verification while first bringing the
source capture window to the foreground. Other positioning or registration failures are
`captureActivationSetupFailed`. Attempt the foreground fallback exactly once, and only after the normal
path fails. The five outcomes must add up to attempted. Fallback successes cannot exceed capture
activation successes, and attach/detach/retry failures cannot exceed capture activation failures. The
supervisor classifies attach and detach errors as `source-capture/capture-activate/thread_attach_failed`
and `source-capture/capture-activate/thread_detach_failed`, respectively. The five focus restoration
fallback outcomes must also sum to attempted. Successes cannot exceed final `focusRestored`, and the four
failure outcomes must sum to final `focusRestoreFailed`. Every exact restoration failure must be recorded
as a post-hide outcome. Recovered and unavailable indicate non-terminal degraded returns. Capture
retention is `source-capture/focus-release/capture_retained`. A thread detach failure is the existing
terminal `source-capture/focus-restore/thread_detach_failed` error. If either `rawObserved>0` or
`windowObserved>0` holds and `sent==0` holds, record `passed=false` and the corresponding unforwarded
failure code.

## `agent-session-check --json`

- schema: `krasis.lab.agent-session-check/v18`
- Output: basename-based summary of both files, complete `valid`, `pairPassed` and stable issue code

pair issue code:

- `pair_requires_two_reports`
- `invalid_report`
- `duplicate_device_alias`
- `mixed_location_pair`
- `missing_role_pair`
- `non_opposite_edges`
- `mixed_build_revision`
- `modified_build`
- `mixed_duration`
- `mixed_heartbeat_interval`
- `mixed_peer_timeout`
- `missing_pair_source_evidence`
- `missing_pair_destination_evidence`

The file issue includes schema, alias, role, edge, timestamp, build, duration, liveness policy,
`invalid_liveness_evidence`, `insufficient_liveness_evidence`, `liveness_gap_reached_timeout`, pass
consistency, crash guard, `unsafe_destination_input_evidence`, `invalid_cursor_rollback_evidence`,
`unsafe_cursor_rollback_evidence`, `incomplete_source_evidence`, `incomplete_destination_evidence`,
Includes `missing_input_activity_evidence`, `invalid_source_input_evidence`,
`invalid_destination_input_evidence`, `invalid_injection_failure_evidence`,
`invalid_source_pipeline_evidence`, `invalid_control_flow_evidence`, `invalid_failure_evidence`,
`control_flow_failure_observed`, `boundary_not_ready_drop_observed`,
`raw_wheel_observed_without_forwarding`, `window_wheel_observed_without_forwarding`. The resulting file
contains aggregates `sourceInput`, `sourcePipeline`, `controlFlow` and `destinationInput`, but does not
include token code and pointer coordinates. Each file can be valid with either source or destination
evidence, and the entire pair must have at least one file of source evidence and at least one file of
destination evidence. Exit `0` only when both files are strict valid and there is no pair issue.

## `crash-recovery-check --json`

- Input schema: `krasis.lab.crash-guard/v1`
- Output schema: `krasis.lab.crash-guard-check/v1`
- Output: guard report basename, validity, issue, device/build, reason and aggregate release count

The stable issues include errors schema/JSON/file, invalid alias/build/reason/count, non-passing guard,
unexpected reason, dirty build and `no_recovery_attempt`. The raw token code is absent in both the input
report and checker output.

## `phase0-check --json`

- schema: `krasis.lab.phase0-check/v17`
- Output: home/study pair checker result, four recovery checker result, full `passed` issue

The stable issue includes pair cardinality/pass/alias, cross-location build/duration/heartbeat
interval/peer timeout, recovery cardinality, invalid/duplicate/missing device and agent-recovery build
mismatch. `passed` only determines the clean build revision match within the report and does not prove the
identity of the executable or kit as SHA-256. The artifact identity is owned by a separate
checksum/workflow record in the manual runbook.

## Compatibility

The schema that CLI currently outputs or saves is the Phase 0 experimental contract. Since it is not an
official product API, it may change, but when changing, the schema version and related tests are reviewed
together.

## g510 peer-connect result

`app connect` and `app connect-status` return `krasis.cli.peer-connect/v1`
with `peerAlias`, `code` and the exact `id` once acknowledged. Only `connected`
returns exit 0. `pending`, `accepted`, `busy`, `rejected`, `unsupported`,
`unknown_request`, `connection_unconfirmed`, `canceled` and `outcome_unknown` return a
nonzero unsafe/policy result. Malformed or foreign receipts never report
connected. An uncertain submission is not retried; the same ID may be queried.
Existing app-open result codes and schema are unchanged.

Connection admission and terminal observations check the absolute 70-second
deadline (or an earlier caller deadline) around native I/O, including trust resolution. Timer delivery
does not extend this deadline. Pre-canceled commands perform no trust or native
connection queries. A late queued acknowledgement retains its exact ID for later
inspection but cannot trigger another connection or be reported as connected.
