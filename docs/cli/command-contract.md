# CLI command contract

## Linux X11 session monitoring

`krasis-cli watch` is an explicitly started, long-running command. It checks logind for the current
user and graphical login session. It reconnects to the saved trusted peer through the existing
automatic-resume API only when the session is safe. It does not accept `--control-dir`. Only one
watch process per UID may run. Stop it with SIGINT or SIGTERM. It does not create connection settings,
clear manual disconnect intent, add a Linux pre-sign-in service, or enable autostart by default.
`watch` requires the graphical session's `DBUS_SESSION_BUS_ADDRESS`. It defers automatic startup
and reconnection when it cannot verify the current UID's Unix bus and supported screen saver state,
or when the screen saver is active. A logind indication alone does not prove the screen is unlocked.
The command does not substitute another address for a misconfigured bus.

## Preparing pre-login settings for the Protected Input installer

```text
krasis-install.exe --prepare-login PEER
krasis-install.exe --disable-login
```

Run with administrator privileges. Preparation only selects reconnection partners already saved in the
account and requires installation of Protected Input. It does not receive files, execution path, commands,
or keys as arguments. Preparation does not run while an installation transaction is in progress or has not been cleaned up.
Disabling also works for expired or damaged settings. Both commands do
not restart user settings or input services.

Preparation of g263 stores `krasis.login-grant/v2` without expiration. Existing v1 approvals must be
explicitly converted once and do not automatically renew. Automatically renews certificates with existing
role keys and continuously checks for trust revocation, manual release, auto-start release, and key
replacement. The actual reboot connection is verified separately. This option is not yet exposed to
management apps. The resulting schema and exit code are owned by `output-and-exit-codes.md`.

`credential show` additionally displays `automaticRenewal:true` and `keyFingerprint` in the role key.
`fingerprint` is the existing pairing principal and notBefore/notAfter is the validity period of the
certificate to be presented. `credential renew` is a role key replacement command, so it is not executed
for automatic certificate renewal purposes. Re-pairing is required after key replacement.

## Product CLI `krasis-cli`

`doctor` compares the UI, agent, Protected Input installation, and service as read-only. JSON is output even without an
agent. `update wait ALIAS ID [--timeout DURATION]` waits for the verified application completion of the
task ID returned by `send`, with a default of 2 minutes and a maximum of 10 minutes.
`clipboard status ALIAS` also displays file preparation, transmission, reception, and clipboard
application and limited failure reasons. The detailed schema and exit code are owned by
`output-and-exit-codes.md`.

The official product CLI mainly uses the resident agent's authenticated local API. Local diagnostic export
and update bundle verification work offline.

```text
krasis-cli [--json] help
krasis-cli --help
krasis-cli [--json] relaunch
krasis-cli [--json] app repair
krasis-cli [--json] app recovery-status
krasis-cli [--json] [--control-dir DIR] app open ALIAS
krasis-cli [--json] [--control-dir DIR] app open-status ALIAS REQUEST_ID
krasis-cli [--json] [--control-dir DIR] status
krasis-cli [--json] [--control-dir DIR] diagnostics
krasis-cli [--json] diagnostics export
krasis-cli [--json] [--control-dir DIR] diagnostics status
krasis-cli [--json] [--control-dir DIR] diagnostics send ALIAS
krasis-cli [--json] [--control-dir DIR] diagnostics collect ALIAS
krasis-cli [--json] [--control-dir DIR] diagnostics collect-status ALIAS REQUEST_ID
krasis-cli [--json] [--control-dir DIR] diagnostics wait ALIAS REQUEST_ID [--timeout DURATION]
krasis-cli [--json] [--control-dir DIR] topology
krasis-cli [--json] [--control-dir DIR] connect ALIAS
krasis-cli [--json] [--control-dir DIR] disconnect
krasis-cli [--json] [--control-dir DIR] pair begin ALIAS --allow-inbound-control
krasis-cli [--json] [--control-dir DIR] pair confirm PAIRING_ID CODE
krasis-cli [--json] [--control-dir DIR] pair cancel PAIRING_ID
krasis-cli [--json] [--control-dir DIR] trust list
krasis-cli [--json] [--control-dir DIR] trust revoke SHA256_FINGERPRINT
krasis-cli [--json] [--control-dir DIR] safe-stop
```

`help` and `--help` show the entire command without an agent. `help --json` returns whether an agent is
needed for each command and whether the command can change state. `--control-dir` cannot be used.

Each global option may appear once, either before or after the command. An alias must be valid UTF-8,
contain 1–64 characters, have no surrounding whitespace, and contain no control characters. A pairing ID
is 32 lowercase hexadecimal characters. A code is 6 digits. A fingerprint is 64 lowercase hexadecimal
characters representing SHA-256. Reject invalid values before calling the local API.

`pair begin`'s inbound-control approval is an explicit consent that cannot be omitted. `safe-stop` safely
terminates the entire session owned by the agent, so `disconnect` is used for general disconnection.
A `topology` result of `UNCONFIGURED` does not indicate a saved layout. The CLI does not guess a default screen edge.

`diagnostics export` stores verified local event records in
`%LOCALAPPDATA%\Krasis\diagnostics\support-latest.json` without a running agent. Only existing files are
replaced and no network transfer is performed. `--control-dir` cannot be used.

`diagnostics collect ALIAS` saves this PC's new diagnosis and asks the trusted peer for a fresh report. Wait up to 30 seconds and return `saved` when both files are saved to this PC. If it is not
received even after a period of time, `pending` and the request ID are returned. In this case, do not
restart the command, but confirm with `diagnostics collect-status ALIAS REQUEST_ID` or wait until
completion with `diagnostics wait ALIAS REQUEST_ID [--timeout DURATION]`. The default waiting time is 2
minutes, 1 second to 10 minutes, and is not recollected or retransmitted. the peer must also be g96
or higher. If the peer is offline or the request is not processed within 1 minute, it becomes `EXPIRED`.

`relaunch` reruns `krasis.exe`, which last opened the window. When running, brings the existing window to
the front. It can be used even if the agent is terminated, and `--control-dir` and execution path
arguments are not accepted. After starting UI, `%LOCALAPPDATA%\Krasis\launch\krasis-cli.exe` is prepared
with a fixed recovery command. After confirming that the agent starts from g190, the actual build revision
is recorded. After successfully preparing CLI and `Krasis.cmd`, replace the execution record. Registration
failures are diagnosed with a fixed step code of `launch_record_<stage>_failed` without path or source
errors, and existing execution records are maintained. If you update to a different executable folder, the
previous record is preserved in `previous.json`. From g136, deletion permission is not requested when
reading the folder of executable file, original CLI, and execution history. Preserves link checking and
EXE hash verification while avoiding sharing conflicts in running folders. You can also open the app by
double-clicking `Krasis.cmd` in the same folder. Starting with g186, when the management app is started, a
shortcut of `Krasis` is registered in the current user's start menu. It does not require administrator
rights or formal installation, and runs `relaunch` of the fixed recovery CLI, so it opens the last
verified app even if the version folder changes. Existing shortcuts that point to different destinations
are not overwritten. Registration failures leave a fixed diagnostic code and do not stop the management
app from running. It can be run as `& "$env:LOCALAPPDATA\Krasis\launch\krasis-cli.exe" relaunch --json`.
If the recorded executable file is deleted or SHA-256 changes, execution is refused. Only if there is no
record, use `krasis.exe` in the same folder as the CLI that executed the command. `launch_requested` is a
successful process execution request and does not guarantee window display or agent connection success.

`app open B` requests to open the app through B's registered management channel. The last UI is executed
only if the peer's agent is alive and the peer allows input control of this device. Both devices require
g109 or higher. The management channel can be used even when the input is disconnected. No path or command
is transmitted. `app open B` waits for up to 70 seconds including the initial query. The execution request
is sent only once, and the same request ID is continuously searched in `pending`, `launch_accepted`, and
`launch_requested`. You need to check the matching `window_ready`, exit `0`. If there is no response, the
other agent returns `peer_unresponsive`. When the CLI waiting limit is over, `window_unconfirmed` is
returned after acceptance, `outcome_unknown` and exit `7` are returned before acceptance confirmation, and
the received request ID is maintained. `app open-status B REQUEST_ID` is searched once and exit `0` only
in `window_ready`. The standby cancellations are `canceled` and exit `7` and do not cancel or resend the
peer execution task. If B's agent is completely terminated, a fixed recovery command must be
executed on B. `launch_accepted` of g190 is the acceptance response of a slow-running task. Continue
querying the same request with `launch_requested`. Opposite `busy` is the final rejection, and local
`query_busy` is queried again. App open inquiry uses a management path that is independent of file,
diagnosis, and clipboard transfer.

`app recovery-status` queries the last reservation recovery receipt and current reservation task
registration status. It does not require any additional arguments from `--control-dir` and can be used
without an agent. Distinguishes between the existence of a receipt and the success of the current task
query. `update_stage_cleanup` of `doctor` is the result of final folder cleaning and is independent of
whether the input connection is normal. In case of failure, only guidance is added and execution is not
performed.

`app repair` verifies the distribution bundle in the same folder as the CLI that executed the command and
then recreates the fixed recovery path. The generation·revision of the bundle must match the executing
CLI. The path argument and `--control-dir` are not accepted and can be executed without an agent. Do not
launch apps, disconnect, network transfer, or change services. Run `krasis-cli app repair --json` from the
latest distribution folder. Success is `recovery_ready`, verification or registration failure is with exit
code 7, and registration failure's `stage` contains only the fixed step name. This command cannot be run
because there is no deployment bundle in the fixed launch folder.

The `krasis-lab` contract below is the Phase 0 experimental surface and has no compatibility with the
product CLI.

- Status: Experimental
- Repository Type: cli-tool
- Executable: `krasis-lab`
- Scope: Phase 0 Windows Input Observation

## Purpose

`krasis-lab` is not a product CLI, but a disposable experimental tool for selecting a Windows input
adapter. Commands and JSON schema remain compatible only during Phase 0 and are not automatically promoted
to the full `krasis` CLI.

All commands that write reports with `--output PATH.json` require that the parent directory already exists
and do not overwrite existing output. In Windows, there must be no reparse point from the volume root to
the parent directory, and verification failure is rejected rather than following the report to another
location.

## Command

### `diagnose`

Diagnoses the current process and the Windows input environment as read-only.

- Usage: `krasis-lab diagnose [--json]`
- Do not install input hook.
- Reports Windows/build, architecture, session, elevation, virtual screen and API capability.
- Suppresses user names, device names, window titles, network addresses, and raw input.

### `capture`

Install the low-level keyboard/mouse hook and report only the cumulative number of events by event type.

- Usage: `krasis-lab capture [--json] [--duration DURATION]`
- If `--duration` is not present, execute up to `Ctrl+C`.
- `--duration` only accepts positive numbers in Go duration format.
- Key value, scan code, input string, pointer coordinates, and target window are not output.
- It does not suppress, alter, or inject input.
- The hook callback only changes the aggregate counter, and output is performed by a separate reporter.

### `selftest-inject`

Check whether the injected classification of `SendInput` and low-level hook travel back and forth in the
same process.

- Usage: `krasis-lab selftest-inject [--json]`
- For selftest only, only two mouse moves `+1/-1` marked with `dwExtraInfo` are injected at once.
- These two events do not create click, wheel and keyboard events and use `MOUSEEVENTF_MOVE_NOCOALESCE`.
- If the cursor position is different before and after execution, it will not be forcibly restored and
  will fail.
- In the low-level hook, only events for which both the injected flag and the selftest marker are
  confirmed are counted as successful observations.
- Execution is limited to an internal deadline and ends after releasing the hook.
- Since `SendInput` is subject to UIPI, it does not mean that it can be injected into a target with a high
  integrity level.

This command verifies the identity of the injected input. Since there is no outbound transmission path
yet, it does not prove full redelivery blocking.

### `stress-selftest`

In the same process, create a new Win32 hook thread for each session and repeat `selftest-inject` to check
session lifecycle and cursor restoration.

- Usage: `krasis-lab stress-selftest [--json] --duration DURATION`
- duration is the window in which a new attempt can be started. The last attempt that has already started
  ends by the internal selftest deadline, so its actual completion may be longer than the request window.
- Stop immediately on the first non-interference failure.
- Attempts that overlap actual physical pointer movements are separated into `interferenceAttempts` and
  are not counted as success or product failure.
- If there is no clean pass, it fails with `no_clean_attempt_completed`.

### `probe`

Run `diagnose`, `selftest-inject`, and bounded `capture` in order on one target laptop and create an
independent evidence file.

- Usage: `krasis-lab probe --device H-A|H-B|S-A|S-B --duration DURATION --output PATH.json`
- There is no need to run all four machines simultaneously, and results from each machine can be collected
  separately on different days and locations.
- `--device` only allows a fixed alias from the equipment ledger instead of the actual host name.
- `--duration` is an aggregate input capture section and only allows positive numbers in Go duration
  format.
- The parent directory of `--output` must already exist and the extension must be `.json`.
- Existing output is not overwritten. After flushing the temporary file to the same directory, attempt
  promotion without replacement.
- Even if the intermediate step fails, it records a partial report of the possible range and a stable
  `failureCode` and terminates with exit `1`.
- Even if selftest fails, physical input capture continues to run, leaving independent evidence in the
  same part of the report.
- Raw key, input string, pointer coordinates, host name, user name, window title, and network identifier
  are not included in the report.

`probe` is a basic evidence collector for each device. It does not verify connectivity, input forwarding,
suppression, crash recovery, or network operation between two laptops.

### `probe-check`

Strictly read one or more `krasis.lab.probe/v1` JSON files and determine evidence validity and
comparability.

- Usage: `krasis-lab probe-check [--json] REPORT.json [REPORT.json ...]`
- unknown JSON field, trailing JSON value, 1 File and schema mismatches exceeding MiB are rejected.
- The output includes only the basename of the input file and does not duplicate the entire local path.
- If two or more are given, device alias duplication, build revision, dirty build, capture duration, and
  completion status are compared.
- The single valid report check is exit `0`. If two or more are valid but cannot be compared, exit `1`.

### `guided-probe`

Check the physical event types of keyboard, pointer, and wheel/buttons step by step without saving the
input information.

- Usage: `krasis-lab guided-probe --device H-A|H-B|S-A|S-B --stage-duration DURATION --output PATH.json`
- The order is `diagnose`, `selftest-inject`, keyboard, pointer, wheel/buttons.
- Even if selftest fails, the three physical-input stages continue to run and preserve the selftest
  failure in the final report.
- Each physical-input stage uses the same user-specified duration.
- The type of missed event is recorded as a stable failure code for each stage, and the remaining stages
  continue to execute.
- If there is a missing stage, `guided_input_incomplete` and exit `1`, but the collected partial evidence
  is preserved.

### `pointer-shadow`

Without suppressing or transmitting actual input, the aggregate relationship between Windows Raw Input
mouse packet and `WH_MOUSE_LL` screen coordinate delta is observed in the same bounded section.

- Usage:
  `krasis-lab pointer-shadow --device H-A|H-B|S-A|S-B --edge LEFT|RIGHT --duration DURATION --output PATH.json`
- `--edge` is the physical screen boundary to be verified on the device.
- The user moves the cursor to the designated edge and continues to move outward until capture ends.
- Raw input registration and low-level mouse hooks are used for observation only and do not suppress,
  inject, or forward input to the network.
- Only raw packets, hook events, and aggregate counts of edge signatures are stored in the report. Pointer
  coordinates, delta value time series, device name, key and window information are not stored.
- If even one injected pointer move is mixed, it will fail with `injected_pointer_interference`.
- Exit `0` requires both continued observation of raw relative outward packets at the edge defined by the
  hook and evidence of edge loss. Edge loss means the legacy hook's X coordinate remains fixed at that
  edge or the hook sees fewer outward moves than there are raw outward packets.
- This command does not implement or verify production Raw Input source, 1000Hz buffering, suppression, or
  cross-device pointer quality.

### `wheel-surface`

On a Windows device, `WH_MOUSE_LL` and Raw Input are aggregated to determine which input surface the same
wheel operation is exposed to. No network, peer credentials, or second laptop are required.

- Usage: `krasis-lab wheel-surface --device H-A|H-B|S-A|S-B --duration DURATION --output PATH.json`
- `--duration` is a positive number in Go duration format, the `--output` parent directory must exist in
  advance, and the extension must be `.json`.
- Existing output is not overwritten. After flushing the temporary files in the same directory, attempt
  promotion without replacement.
- During capture, perform pointer movement, left/right click, and two-finger vertical/horizontal scroll.
  Physical input is only observed and is not suppressed or passed on to the network.
- At the start and end, respectively, insert `MOUSEEVENTF_MOVE|MOUSEEVENTF_MOVE_NOCOALESCE` relative
  movement `+1/-1` sentinel pair into `SendInput`. A total of four events have Krasis-specific tags, and
  the hook callback only observes and swallows the tagged `WM_MOUSEMOVE`. Since wheel sentinel is not
  used, raw input wheel evidence is not polluted.
- If the hook is not installed or removed during execution, the cursor may move instantly. The net sum of
  the pair is 0, but this does not guarantee that it is completely harmless or invisible. Save important
  work and run it on a blank screen for testing.
- The report stores only the hook's physical move/button and physical/synthesized vertical/horizontal
  wheel count, Raw Input packet·zero-device·tagged-injected·vertical/horizontal wheel count, signed delta
  sum/absolute value accumulation, and sentinel requested/inserted/observed/swallowed count. Coordinates,
  individual deltas, and device/window names are not stored.
- `passed=true` means that at least one of collection·sentinel health and non-sentinel physical move or
  physical button down/up is normal. If there is an actual interaction, `NEITHER` with a physical wheel
  count of 0 can also pass as a valid diagnosis result.
- `signature.observedPath` is one of `HOOK_AND_RAW`, `HOOK_ONLY`, `RAW_ONLY`, and `NEITHER`. The
  standalone `HOOK_AND_RAW` only proves the observation of the two input surfaces and does not determine
  production suppression·mapping·send ownership.

The 0 wheel of the past `agent-session` does not prove the absence of a Raw Input wheel. This is because
the raw mapper at the time intentionally ignored `RI_MOUSE_WHEEL` and `RI_MOUSE_HWHEEL`. Standalone
`77/77` `HOOK_AND_RAW` refute the absence hypothesis, but the aggregate count alone does not prove the
same OS event or owner separation.

### `touchpad-surface`

Check in aggregate on one device whether the two-finger gesture of the Windows 11 Precision Touchpad
appears on the surface of the `WM_POINTER` touchpad-capable foreground window. Network, peer credentials
and a second laptop are not required.

- Usage: `krasis-lab touchpad-surface --device H-A|H-B|S-A|S-B --duration DURATION --output PATH.json`
- A visible top-level test window opens and requests foreground. Run in an empty saved test environment
  and do not switch or close windows during capture.
- Windows dynamically checks 11 `RegisterTouchpadCapableWindow` and `GetPointerType`. If there is no API,
  a partial report and exit `3` are returned.
- During capture, perform two-finger vertical/horizontal scroll within the test window.
- The pointer message records only the aggregate count and `PT_TOUCHPAD` classification and passes them
  all to `DefWindowProc`. The legacy vertical/horizontal wheel is also counted separately, but it is not
  clear which device or conversion path it came from.
- Pointer ID, coordinates, delta, timestamp, device path, window handle·title and raw message are not
  included in the report.
- Foreground loss, API/registration failure, `PT_TOUCHPAD` pointer not observed, and early termination are
  preserved as stable failure. `LEGACY_ONLY`, in which only the legacy wheel was observed, is a valid
  partial diagnosis, but does not pass.
- This command does not change or verify production suppression, mapping, queue, send or injection owners.

In gram13 `agent-session/v12`, the active pointer move/button was observed, but the hook, composition, and
raw wheel were all `0`, and the two-finger scroll operated in the local window. This command is the next
diagnostic to narrow down the unobserved surface and does not change the production owner based on the
results alone.

### `peer-probe`

Verify the actual TCP, TLS 1.3 mTLS, `krasis/1` ALPN and ordered peer frame contracts between two laptops
in the same location.

- listener usage:
  `krasis-lab peer-probe listen --device ALIAS --address ADDRESS --ca CA.pem --cert CERT.pem --key KEY.pem --output REPORT.json [--timeout DURATION]`
- Connector usage:
  `krasis-lab peer-probe connect --device ALIAS --address ADDRESS --server-name NAME --ca CA.pem --cert CERT.pem --key KEY.pem --output REPORT.json [--timeout DURATION]`
- The listener and connector must use different identities signed by the same test CA. The connector's
  `--server-name` must match the name of the listener certificate.
- In one execution, two independent connections are created consecutively using a new random session ID
  and epoch.
- Each connection performs lease request/grant/commit, relative pointer move envelope verification, and
  lease revoke. It does not actually move the pointer or inject input.
- The report does not store address, certificate contents, fingerprint, session ID, epoch, or raw input.
- `--output` does not overwrite existing files. Even in case of failure, possible partial reports are
  saved.
- The default timeout is 2 minutes and can be specified separately on both sides.

This command verifies actual peer network and protocol compatibility, but does not verify Windows hook
suppression, `SendInput`, cursor entry, or crash recovery. You can run the procedure on each device pair at different times.

### `peer-credentials`

Create a short-term mTLS credential bundle locally for `peer-probe`.

- Usage: `krasis-lab peer-credentials --output DIRECTORY --server-name NAME`
- `DIRECTORY` must not exist and does not overwrite existing files or directories.
- The test CA private key is discarded after signing the listener and connector identities in memory and
  is not saved as a file.
- In `listener/` and `connector/`, create public certificates `ca.pem`, `identity.pem`, and
  `identity-key.pem` for each role and `peer.pem` for the other role. There is no private key in
  `peer.pem`.
- In Windows, the inherited DACL of each role directory and `identity-key.pem` is removed and full control
  is allowed only to the current user and `SYSTEM`. Private key load re-verifies the absence of reparse
  points in the same DACL and entire path, and fails-closed if there is a mismatch.
- The identity validity period is 24 hours from the time of creation. This is not a product certificate
  lifetime policy.
- Identity load and `trust import` are rejected before handshake or store mutation if the current time is
  outside the certificate validity period.
- `--server-name` is the DNS name or IP address that the listener will actually access from the connector.
- Do not copy the entire bundle to two devices. Copy only `listener/` to the listener and `connector/` to
  the connector.

This command does not implement product pairing with explicit user confirmation. The generated key is
deleted after the test is completed and is not included in Git, synchronization drive, report, or support
bundle.

### `peer-credentials-protect`

Lock the role-specific credential directory copied to another Windows laptop back to the current user of
the target laptop.

- Usage: `krasis-lab peer-credentials-protect --directory ROLE_DIRECTORY`
- `ROLE_DIRECTORY` must directly include `identity-key.pem`.
- If there is a reparse point in the directory or private key path, or the private key is not a regular
  file, it fails without change.
- If successful, a protected DACL with child inheritance is applied to the directory and a protected DACL
  without inheritance is applied to the private key. Both allow only the current user and `SYSTEM`.
- This command does not guarantee that keys that may have already been exposed have been made safe again.
  Discard keys from untrusted locations or accounts and regenerate the bundle.

### `trust`

Manage durable authorization records for each peer.

- import: `krasis-lab trust import --store DIRECTORY --peer-cert PEER.pem --alias NAME --allow-inbound-control`
- list: `krasis-lab trust list --store DIRECTORY [--json]`
- revoke: `krasis-lab trust revoke --store DIRECTORY --fingerprint SHA256`
- `DIRECTORY` is dedicated to `trust.json` and `.trust.lock` and must be under a parent that is a
  protected DACL dedicated to the current user and `SYSTEM`. In Phase 0, `trust/` is used under the role
  directory that completed `peer-credentials-protect`.
- Import only stores the certificate fingerprint and EKU role and does not duplicate the certificate body
  and private key. Imports that do not specify the inbound capability flag are rejected.
- Fingerprint duplication, re-registration of discarded records, discarding of non-existent fingerprints,
  and repeated revoke are rejected.
- Since list is an explicit management command, it outputs fingerprint. It is not copied to reports and
  general diagnosis logs.
- Mutation uses non-blocking process lock, revision increment, and flush followed by atomic replace. Lock
  contention, damage, unknown field, trailing JSON, schema·DACL mismatches are fail-closed.
- During execution, `agent-session` rereads the protected store at each inbound lease authorization. A
  reload error or discarded record does not return to the existing allowlist and denies the lease.
  `trust revoke` does not asynchronously terminate a lease that is already active.

### `agent-session`

This is an experimental Phase 0 command that runs an actual low-level hook, boundary suppression, mTLS
peer session, and `SendInput` destination adapter bounded on two Windows devices.

- Usage:
  `krasis-lab agent-session listen|connect --device ALIAS --address ADDRESS [--server-name NAME] --ca CA.pem --cert CERT.pem --key KEY.pem --trust-store DIRECTORY --edge LEFT|RIGHT --duration DURATION --heartbeat-interval DURATION --peer-timeout DURATION --output REPORT.json --guard-output GUARD.json [--stop-file PATH] [--rearm-distance PIXELS] --allow-live-input`
- If `--allow-live-input` is not present, it will not be executed. This flag is an explicit confirmation
  that the actual keyboard/mouse event is suppressed, transmitted, and injected.
- `--duration` is required and must be capable of round-tripping in milliseconds, an integer equal to or
  greater than 1ms. Indefinite execution is not allowed.
- The remaining validity period of the identity certificate must cover the entire requested `--duration`.
  This is checked just before preparation and when the actual run deadline is confirmed. If it is
  insufficient, it fails with `credential_lifetime_insufficient` before executing the live listener·hook
  or through preparation cleanup. Since it does not renew automatically, a new pair must be created.
- `--heartbeat-interval` and `--peer-timeout` must also be integers of milliseconds greater than 1ms, and
  timeout must be longer than interval. There are no product default values, and the same experimental
  values are specified in the four reports of the same Phase 0 evidence set.
- The listener and connector only use identities for each role created by `peer-credentials`.
- `--trust-store` is a dedicated directory created first with `trust import`. Strictly validated at
  startup and read again at each inbound lease authorization. TLS peer fingerprint·If the role is
  different from the record or the record is revoked/no authority, the lease is rejected and reload
  failure is also fail-closed. Revocation during execution is applied from the next lease, but does not
  forcibly terminate an already active lease.
- `--edge` is the end of the screen that moves from this device to the other device. The laptop on the
  left is generally `RIGHT`, and the laptop on the right is `LEFT`.
- `--rearm-distance` must be larger than the cursor entry inset and smaller than the current single screen
  width. If it goes out of range, it ends before the live hook starts with
  `return_boundary_config_failed`.
- `--stop-file` is an optional local safe shutdown signal. When specified, it must be a third path that
  does not yet exist in the same directory where the report and guard report are located. If a regular
  file occurs in the path during execution, the agent terminates with the existing context cancellation
  and `ReleaseAll` cleanup path instead of process kill and consumes the signal file. Directory monitoring
  errors or paths that are not regular files are left as fail-closed `stop_file_monitor_failed`. This flag
  does not create a peer protocol or remote termination permission, nor is it a secret channel exclusive
  to the GUI launcher.
- As per MVP, if there is not exactly one active monitor, the hook will not start and will fail.
- If the source foreground GUI thread is in a menu, system menu, popup menu, mouse capture, or move/size
  loop, or the key·mouse button is pressed, the boundary intent is blocked locally and the request is not
  sent. After finishing the local interaction, you must rearm the cursor inward and reach the border
  again. If the status inquiry fails, remote entry is not allowed and the session is terminated as
  fail-closed.
- Do not activate source suppression before the destination grant.
- After the outbound grant, activate the source queue and then activate the Windows 11 touchpad-capable
  capture window as the foreground under the current edge cursor. The touchpad and general mouse wheel in
  the active section make only `WM_MOUSEWHEEL/HWHEEL` of this window as payload, and the low-level hook
  wheel passes it to the window after observation.
- If the capture window does not become foreground, the destination prepared entry is rolled back to
  `LeaseAbort`. If the foreground is lost while active, the session fails. In local return and failure,
  the capture registration window is first released, then the source queue is turned off and the previous
  foreground window is conditionally restored.
- The active source does not start in a Windows build without the named `RegisterTouchpadCapableWindow`
  export.
- The destination cursor entry is prepared in `LeaseRequest`, but is maintained with the runtime
  `INBOUND_PENDING` effect even after `LeaseGrant`. After the source session and capture are prepared, you
  must receive exact `LeaseCommit` to confirm `INBOUND_ACTIVE` and cursor entry. `LeaseAbort`, in EOF and
  intermediate failures, the previous snapshot is restored only when the current cursor is the same as the
  confirmed entry coordinates.
- physical `Ctrl+Alt+Shift+F12` immediately stops the currently active source session. The F12 terminator
  does not transmit remotely or suppress it locally, and the supervisor does not reconnect after emergency
  release.
- A separate crash guard process of the same executable ACKs the token before destination down and removes
  it after successful up. Protocol v2 distinguishes between new prepare and existing repeat tokens, and
  removes the record with cancel without injection only when the new press is confirmed as `NOT_APPLIED`.
  Records of partial·unknown results and failed releases are maintained. If the guard terminates first or
  the remaining tokens are not released during normal termination, the session fails.
- The hidden Windows lifecycle monitor processes suspend/resume, session lock·disconnect·logoff, shutdown,
  and display change as terminal events. Existing connections are not resumed, and diagnostics and rearm
  are performed again only on new runs after source cleanup and crash guard disarm.
- The default rearm distance is 32px and the activation gap is 0px. The same distance is applied to the
  hysteresis of the return detector immediately after destination entry, so that it does not immediately
  return to the remaining delta of the entry edge before confirming the inward movement. This is the Phase
  0 safety experimental value and is not the product UX default value.
- In the report, only the executed heartbeat interval and peer timeout, number of successful heartbeat
  transmissions and receptions, number of receive gap samples within the same session and maximum gap,
  success input count, input injection failure certainty count, cursor rollback result count and
  supervisor state are stored. Address, certificate, session/epoch/lease, key code, pointer coordinates
  and delta are not stored.
- `--guard-output` must be another new JSON path in the same directory as the agent report. Guard records
  only the aggregate release count from normal `DISARM` or parent pipe `PARENT_EOF` to this file.

Even if safely terminated due to duration or user cancellation, the authenticated active session,
successful heartbeat transmission and reception 2 times each, one receive gap sample of the same session,
maximum receive gap smaller than peer timeout, and if there is no local input activity evidence are
`passed=false` and exit `1`. Local evidence is a combination of a queued boundary intent and a
successfully transmitted source input, or a combination of a destination entry and applied input. If there
is even one input injection failure, the cursor rollback result total is different from the number of
attempts, or there is a rollback failure, it also does not pass. Successful restoration and
non-restoration that protects the user's cursor movement are recognized as safe results. Emergency release
is an intended safety operation, so exit `0` but does not change to `passed=true`.

### `agent-session-check`

Strictly determines whether the `krasis.lab.agent-session/v21` report collected from two devices in the
same location proves a bounded peer input experiment. The checker schema is
`krasis.lab.agent-session-check/v18`. v21 verifies source queue stay and destination input disposition
conservation.

- Usage: `krasis-lab agent-session-check [--json] REPORT-A.json REPORT-B.json`
- It accepts exactly two files and rejects unknown fields, trailing JSON, files exceeding 1MiB, and schema
  mismatches.
- If the sum of source/destination action, injection failure and cursor rollback classification counter
  exceeds the range of `uint64`, pass is not calculated with the wrapped value and the evidence is
  rejected.
- The control-flow stage total and supervisor failure count must also match the existing
  source/destination/capture aggregate without overflow. If there is even one not-ready boundary drop or
  explicit step failure, it is rejected regardless of `passed=true` inside the report. `blockedLocalMenu`
  and `blockedLocalInteraction` are not counted as step failures because they are intended local blocks
  that end before the request.
- The file path leaves only the basename in the result.
- Only the combination of `H-A/H-B` or `S-A/S-B` is recognized as the same pair.
- Each listener/connect role requires the opposite edge, the same clean build revision, requested
  duration, heartbeat interval, and peer timeout.
- Both reports must have `completed=true`, `passed=true`, lifecycle monitor and crash guard start/normal
  shutdown, no lifecycle event and rearm required, final supervisor `STOPPED`, authenticated active
  session, minimum liveness aggregate and source or destination input evidence. For the entire pair, there
  must be at least one report of queued boundary intent, successfully transmitted source input, and
  destination entry·input·return arm. Exact count matching in both directions is not required. All input
  injection failures must be 0, and all cursor rollback attempts must be classified as restored,
  unrestored, or failed, and there must be no failures.
- The wheel pipeline maintains the existing forging/summation relationships of `hookObserved`,
  `synthesizedObserved`, `mapped`, `queueAccepted`, `queueRejected`, `rejectedInactive`,
  `rejectedInvalid`, `rejectedOverflow`, `sent`, and `sourceInput.wheels`. This includes `rawObserved`,
  which counts non-zero raw wheel axis without a valid tag in the active source session, `activeHookMoves`
  and `activeHookButtons`, which counts physical hook move/button callback without tag, `windowObserved`
  of capture window legacy wheel, capture activation/deactivation, and focus restore classification. These
  values are aggregates, so they do not correlate the same OS event, do not require exact equality, and
  do not imply suppression or payload ownership of Raw Input. Bounded thread-input fallback is allowed
  once only when the normal foreground path fails, and the fallback attempt must be preserved as exactly
  one of success·attach failure·detach failure·retry API rejection·verification loss. Saved-focus
  restoration also allows a symmetric fallback only when the normal path fails and must preserve the
  relationship between the same five outcomes and the sum of the final focus results. If there is a source
  action, there must be capture activation, the sum of activation/deactivation and focus results must
  match, and there must be no focus restore failure. A report that is `rawObserved>0` or
  `windowObserved>0` but is `sent==0` must fail with a stable unforwarded code, respectively.
- The supervisor's session failure is classified into stable `component`, `phase`, and `code` triple
  counts. Triples cannot overlap, the count sum is equal to `sessionFailures`, and `firstFailure` must be
  included in the distribution. The raw error string is not included in the report or checker output.

Even if the report is valid as JSON, if the pair condition is not met, exit `1`. Emergency release reports
are preserved as evidence of safe operation but are not promoted to pair pass.

`agent-session`'s own runtime evidence gate also requires entry, return arm, and action when recognizing
the destination as a single input activity. If the destination action or cursor rollback classification
counter sum exceeds the `uint64` range, the report is not made pass.

### `crash-recovery-check`

After the parent agent is forced to terminate, a report left by a separate guard is strictly judged.

- Usage: `krasis-lab crash-recovery-check [--json] GUARD.json`
- `PARENT_EOF`, clean build, `attempted>=1`, `released=attempted`, `remaining=0`, and `passed=true` are
  all required.
- Normal `DISARM`, empty recovery, protocol failure and hand-corrected unknown field reports do not pass.

### `phase0-check`

The checker combines crash recovery reports from two device pairs, even when collected on different dates.

- Usage: `krasis-lab phase0-check [--json] --home REPORT x2 --study REPORT x2 --recovery REPORT x4`
- Use `--home` for `H-A/H-B` and `--study` for `S-A/S-B`, and the clean build revision and duration of your agent
  report must be the same.
- Recovery requires four aliases exactly once and the agent report and build revision must be the same.
- The collection time and location may be different. There is no need to run all four devices
  simultaneously.
- Comparison of checkers with the same revision does not prove executable byte identity. Whether or not
  the same artifact is used is separately checked through the runbook's workflow run·commit·kit checksum
  record, and without that record, even if the checker is `passed=true`, it is not grounds for completing
  the entire Phase 0.

## Output method

- The default output is a human-readable cumulative snapshot.
- `--json` outputs one JSON object per line.
- The default reporting interval of `capture` is 1 second in the current experimental implementation.
  This is not a product performance goal, but a sampling cadence for observation.
- `selftest-inject`'s short deadline and sampling cadence are also not product delay goals, but finite
  safety experiment boundaries.
- The duration of `probe` is specified by the collector for each equipment and recorded in millisecond
  units in the report. Results of different durations are not treated as performance comparisons under the
  same conditions.

## Cancellation and Termination

- When `Ctrl+C` or `--duration` expires, a termination message is sent to the Windows message loop and the
  hook is released.
- Upon termination, the last cumulative snapshot is reported once more.
- Since there is no input suppression, crash guard and `ReleaseAll` are not yet responsible for this
  command.

## Support border

- Official support targets have not yet been confirmed.
- The current experimental implementation uses low-level hooks on Windows.
- On other operating systems, it exits with an explicit unsupported error.
- The operation of the administrator application, UAC and secure desktop has not yet been verified.

## Change rules

If you change the command, flag, JSON field, or exit code, this document,
`docs/cli/output-and-exit-codes.md`, and related tests will also change.

## g510 peer connection control

`krasis-cli app connect ALIAS --json` submits one request for that trusted PC
to connect back to the caller using its existing saved profile. It waits at
most 70 seconds and reports `connected` only after the remote supervisor has
observed CONNECTED for the exact request fingerprint. `app connect-status
ALIAS ID` reads the same receipt once without submitting another request.
The local authenticated `/v1/app-open` endpoint accepts `CONNECT` (no ID) and
`CONNECT_STATUS` (exact ID); the separate paired mTLS management channel uses
`/v1/peer-connect`. No input-transport messages, addresses, executable paths,
credentials or arbitrary arguments are accepted. An old peer returns unsupported.

The receiver must retain current trust and AllowInboundControl permission.
Actual Connect admission rechecks the fingerprint, permission and cancellation
after preflight. Another active session or one still disconnecting is busy;
the request cannot stop it, elevate, repair, modify settings or install anything.
An explicit delegated request can start a manually stopped saved connection;
ordinary automatic resume retains its existing manual-stop gate.

The sender owns one outstanding request with a nonrenewable 60-second deadline.
The receiver owns at most one cancelable connect job and 64 process-local exact
receipts, retained for two minutes with a three-second per-peer new-request limit.
Manager shutdown cancels and joins its job. Repeated polling of the same ID
reads the receipt, never repeats Connect. Unknown delivery is not automatically
resubmitted. Timeout means connection_unconfirmed, not proof of no side effect.

## Workspace migration preview

Run `krasis-cli --json migration check` on the new agent before staging.
It returns counts, a staging revision and the SHA-256 plan digest. `outdated` on
check indicates drift since staging. Resolve conflicts and missing references
in the existing preferences before trying again. Review permissions separately.

- `migration pair-status` reads the isolated two-device journal without
  starting a session. It reports `pair_none`, `pair_prepared`, `pair_committed`,
  `pair_release_pending` or `pair_retired`. The revision identifies the local
  stage. A pending release includes a currently held lease. It does not
  by itself indicate a failure. The command returns no pairing identifiers.
  For a replacement-aware pair the command also prints local and peer key
  generations and a replacement state. `no_grants` means the old permissions
  have been cleared. `permissions_reviewed` does not imply every direction
  was enabled. The CLI cannot authorize a replacement or issue permissions.
- `migration layout-preview REV` compares a saved topology revision with
  current trust and saved display confirmations. Use a revision from
  `oldestLayoutRevision` up to but excluding `layoutRevision` in
  `migration pair-status`. These numbers are independent of the staging
  revision. The active layout is not a restore candidate. `layout_checked`
  is a local inspection only. A changed plan, unavailable device, unconfirmed
  display, identical layout or unsettled decision requires review. No
  physical display is probed and no changes are applied.
- `migration stage REV OP PLAN` checks a fresh import against the digest and staging revision.
- `migration status [OP]` reads the current receipt or looks up one of the last
  17 operations. `previous_stage` and `previous_rollback` describe historical
  requests. Only unqualified status reports the current state.
- `migration rollback REV OP` removes the proposal while retaining a receipt.
  To restore, run check again and stage the reviewed plan with a fresh OP.
  Historical receipts contain no snapshot of removed settings.

REV is canonical unsigned decimal. OP is a new random 32-character lowercase
hex string. PLAN is the 64-character lowercase hex digest from check.
Retry the latest mutation with identical arguments after a lost response.
`stale`, `unknown_operation`, `unavailable` and `review_required` return
`ExitUnsafeState`. Invalid command arguments return `ExitUsage`.
These operations never activate the proposal. While the integration journal
holds a non-retired decision, changing or clearing its staged proposal is
blocked. A repeat of the last successful staging operation is still readable.

## Joint cutover rehearsal

Use disposable paired profiles only. Build the agent and standalone tool
with `-tags workspace_preview`. Run the migration check and stage the
proposal on each host first. Stop input on both hosts. The preview command
does not start an agent or choose a default profile.

Run `krasis-cutover ABSOLUTE_CONTROL_DIR REVIEW.json` on each PC. Keep
the JSON private and within 8192 bytes. Its fields are:

- `intent` is `activate`, `layout`, `withdraw` or `input` (see below). Use the same random 32-character
  lowercase hex `operation` on both PCs and retain it for withdrawal.
- `revision` is 1 at activation and the current shared revision thereafter. `stage` is the
  local staged revision. The two local staging counters may differ.
- `port` is the same free TCP port on both hosts (1024 through 65535).
  Avoid the paired input port and its following auxiliary port.
- `review` includes local `Plan` and paired `Peer` (64 lowercase hex
  characters each), distinct `LocalDisplay` and `RemoteDisplay` (32
  lowercase hex characters each), and `Send` and `Receive` objects.
  Each object has boolean `Input`, `Text`, `Images` and `Files` fields.
  Omitted grants are false. Exchange display roles and send/receive
  directions on the second PC. Use the same display IDs for withdrawal.
  The operator supplies these reviewed IDs. Physical detection is not
  part of this rehearsal. Do not include an approval in the file.

Review the operation, screen IDs, edge and permissions before typing the
displayed intent on each PC within eight seconds of the other. Enter
alone cancels. Exit 0 means local confirmation, 2 means invalid input
or cancellation, and 1 means blocked or unconfirmed. If either response
is missing, inspect `migration pair-status` and repeat with the same
files on both PCs. For joint withdrawal use the current revision without a layout draft and
confirm again. Keep the journals and the original pairing intact.
The existing migration rollback command only clears a staged proposal.

### Joint layout review

Stop input on both hosts. Keep the original operation, grants and display
IDs. Set `intent` to `layout` and add this example `layout` object with a
fresh shared 32-character lowercase hex ID.

```json
{"id":"0123456789abcdef0123456789abcdef","edge":"TOP","overlap":{"local":{"start":10,"end":70},"remote":{"start":25,"end":85}}}
```

Use BOTTOM and exchange the local and remote spans on the other host.
Percentages run from left to right on horizontal edges and top to bottom
on vertical edges. Use integers from 2 through 98 with a minimum spread
of five. Confirm the displayed values on each host by typing `layout`.
Check for `layout_committed` on both. If uncertain, repeat the same files.

To undo the first edit at revision 2, use a new shared ID and replace the
draft with `{"id":"fedcba9876543210fedcba9876543210","restore":1}`.
Approval commits revision 3 using the retained geometry. Remove the
draft and set the current revision before starting input or withdrawing.
This operation excludes split and replacement reviews.

### Native input preview

After both activations, change only `intent` to `input` in each local
review. This permits **real keyboard and mouse input**. Use isolated
test desktops with one display each, reciprocal input grants and working
Windows installed input or Wayland capture and remote input. Type `input`
on both PCs. Respond to any OS prompts locally. Exit 0 with
`input_starting` confirms local startup only. Check session status on
both hosts before testing. An agent can keep waiting for the other end.

Run `krasis-cli --control-dir ABSOLUTE_CONTROL_DIR disconnect` to end
sharing. Stop both agents' sessions before joint withdrawal. If readiness
reports an outstanding release after shutdown, verify local input recovery
before continuing. Do not delete the journal or bypass the stop.

## Split-edge lab commands

- `krasis-lab split-screens` reads the local GNOME Mutter or Windows
  display configuration as JSON. Keep the opaque display IDs and desktop
  geometry private. It does not request input control.
- `krasis-lab split-edit PLAN.json SEGMENT START END` edits one source
  span by one-based index in an existing experimental split draft (regular
  file up to 64 KiB). Use integer percentages, e.g. `1 2 49`. The command
  validates the entire result and writes a sorted, incremented revision to
  stdout. Save it separately. It never overwrites, approves or activates
  the input file. Reconfirm the new revision before use.

Exit codes are 0 for success, 1 for runtime errors, 2 for invalid arguments
or draft, and 3 for unsupported discovery. Neither command changes the
desktop configuration or opens a peer connection.

### 1.0 전환 실험용 명령

두 PC 모두 `workspace_preview` 빌드와 격리된 TEST 프로필을 사용한다.
기존 짝의 `activate`를 양쪽에서 완료하고 입력을 정지한다. 일반 배포판에는
전환 기능을 열지 않는다. 아래 명령은 위의 검토 파일과 같은 형식을 사용한다.

1. `intent`를 `group-status`로 바꾸고 `approval`, `layout`, `group`을 제외한다.
   양쪽에서 `krasis-cutover ABSOLUTE_CONTROL_DIR REVIEW.json`으로 조회한다.
   `ID`, `Floor`, `Revision`이 일치하고 `Outstanding`이 거짓인지 확인한다.
   `capabilities`도 같은 정보를 반환한다. 각 PC의 로컬 검토 값은 그대로 둔다.
2. `intent`를 `upgrade`로 바꾼다. 최상위 `group` 객체의 `group`, `expected`,
   `revision`은 각각 위 세 값이다. `id`는 양쪽에 동일하게 새로 발급한 소문자
   32자리 16진수 작업 ID다. 기존 짝 식별자인 `operation`은 바꾸지 않는다.
   두 PC에서 기기, 방향, 허용 범위를 검토한 뒤 같은 명령을 확인한다.
3. 상태를 다시 읽고 현재 세대와 새 작업 ID로 `session`을 양쪽에서 확인한다.
   이는 양방향 키보드와 마우스를 실제로 시작한다. `input_starting`은 시작 요청
   수락을 뜻한다. 진단 상세 화면의 기기와 조 ID, 상태를 대조한다.
   `reserved`는 영속 예약으로서 연결 성공이나 현재 포인터 방향을 보장하지 않는다.
4. 기존 `krasis-cli connect ALIAS` 한 건을 검사하려면 조회용 파일로
   `krasis-cutover ABSOLUTE_CONTROL_DIR REVIEW.json --check connect ALIAS`를
   사용한다. 활성 신뢰 대상이 하나이고 검토가 통과한 경우에만 예시를 출력한다.
   셸 스크립트를 실행하지 않는다. 생성한 작업 ID만 상대편의 로컬 검토에 반영한다.
5. 복귀 시 양쪽에서 연결을 끊고 해제를 확인한다. 현재 세대와 새 ID로
   `rollback`을 양쪽에서 확인한다. 성공 후 기존 `input`으로 새 세션을 연다.
   중단된 전환은 동일 검토 파일로 재확인한다. 미해제 상태에서는 수동으로
   저널을 지우거나 옛 명령으로 재시도하지 않는다.

`allocation`이 없는 `swap`은 유효한 조 명령을
보내도 `unsupported`를 반환한다. 구형 읽기 응답은 유지한다. 진단용 조 요약은
`X-Krasis-Group: 1`을 요청한 해당 짝의 조회에만 포함한다.

### 1.1 첫 클릭 위치 확인

1.0의 전환을 완료한 격리된 TEST 프로필에서만 사용한다. 양쪽의
`capabilities`에서 `EntryConfirmation`이 참이어야 한다. 이 값은 해당 에이전트의
규격 지원을 나타낸다. 화면 위치를 읽고 지정할 수 있는 입력 장치도 필요하다.
설치형 Windows 입력과 Ubuntu X11의 단일 화면을 대상으로 한다.
Wayland에서는 명령한 좌표와 실제 커서 위치를 독립적으로 대조할 수 없어
`EntryConfirmation`과 `SkipPositions`가 거짓이다. 이 경우 두 PC에서
`session`을 선택해 순차 입력을 검토한다. 자동 전환은 하지 않는다.

- 두 PC에서 위의 `session` 절차를 따르되 `intent`를 `entry-confirm`으로 설정한다.
  조 ID, 현재 세대, 배치 버전과 새 작업 ID를 일치시킨다. 양쪽에서 확인할 때에도
  `entry-confirm`을 입력한다. 한쪽이 `session`을 선택하면 서로 승인할 수 없다.
- 한쪽에서 지원하지 않으면 자동으로 구형 입력을 시작하지 않는다. 일반 순차
  입력으로 돌아갈 때는 연결을 종료하고 양쪽 해제를 확인한 뒤 현재 세대를
  다시 조회한다. 새 작업 ID로 양쪽 모두 `session`을 승인한다.
- 확인이 끊긴 클릭은 자동으로 다시 보내지 않는다. 상대 앱에 이미 적용됐는지
  확인한 뒤 필요할 때만 직접 다시 클릭한다.

### 1.2 대기 중인 이동 대체

1. 양쪽 TEST 프로필에서 먼저 `entry-confirm`으로 연결하고 양방향으로 이동한다.
   `group-status`에서 관측한 이동 묶음 수(`ObservedRuns`), 예상 대체 수(`Replaceable`),
   기준 대기 시간(`BaselineP99Micros`)을 확인한다. 기준값은 100묶음마다 갱신한다.
   기준값이 없으면 지연 악화를 자동 판정할 수 없다.
2. 양쪽 해제를 확인하고 현재 세대를 다시 조회한다. 양쪽에서 `SkipPositions`와
   `EntryConfirmation`이 참이면 1.1 절차에 새 작업 ID와 `skip-positions`를 사용한다.
   한쪽만 선택하면 연결되지 않는다.
3. `Replaced`는 실제 대체 수, `PositionP99Micros`는 적용 모드의 대기 시간(µs),
   `PositionFallback`은 해당 PC에서 감지한 복귀 여부다. 통계는 같은 조와 배치
   버전의 에이전트 메모리에만 남는다. 자동 재연결 시에는 `entry-confirm`으로
   돌아간다. 수동 복귀도 양쪽 해제 후 새 작업 ID로 `entry-confirm`을 승인한다.

### 1.3 두 조 동시 입력

격리된 TEST 에이전트 네 개의 `multi-group` 실험이다. A와 B가 첫 조, C와 D가
둘째 조다. A와 C가 각각 연결을 받는다. 두 조 모두 양방향 입력을 사용한다.

1. 기존에 신뢰한 A–D, C–B 연결 경로도 필요하다. 이 경로는 배정 대조 전용이다.
   A와 C가 연결을 받고 D와 B가 각각 접속한다. 기존 경로와 겹치지 않는 연속
   포트 두 개를 고른다. 실험을 위해 다른 조에 입력이나 파일 권한을 부여하지 않는다.
   경로와 신뢰 설정은 1.0 준비 전에 확정한다.
2. A–B, C–D를 각각 1.0으로 전환하고 `group-status`에서 `MultipleGroups`,
   `ID`, `Source`, `Target`, `Floor`, `Revision`을 확인한다. 두 조의 배치 버전은
   같아야 한다. 세대는 달라도 된다. 각 조의 연결 수신 PC를 Source로 적는다.
3. 기존 검토 파일에서 `intent`를 `multi-group`으로 설정한다. `group`에는 자기
   조의 ID와 현재 세대, 배치 버전을 사용한다. `group.id`는 네 대가 공유하는
   새 작업 ID다. 기존 `operation`과 입력용 `port`는 각 짝의 값을 유지한다.
   네 파일에 아래와 같은 `allocation`을 동일하게 넣는다. 자리표시자는 실제
   32자리 식별자로 바꾸고 각 Generation은 해당 조의 Floor에 1을 더한 값으로 바꾼다.

```json
{
  "allocation": {
    "port": 47000,
    "groups": [
      {"ID":"AB","Source":"A","Target":"B","Generation":3,"Revision":1,"Released":false},
      {"ID":"CD","Source":"C","Target":"D","Generation":3,"Revision":1,"Released":false}
    ]
  }
}
```

4. A와 B에서 먼저 검토하고 `multi-group`을 입력한다. 둘째 조는 C와 D가
   같은 결정을 승인하고 두 대조 경로가 일치한 뒤에만 시작한다. 예시에서는
   A–D가 47000, C–B가 47001을 쓴다. `input_starting`은 시작 요청 수락이다.
   네 대의 연결 상태와 자기 조의 `reserved` 표시를 함께 확인한다.
5. 한 조로 돌아갈 때는 C와 D를 끊고 둘 다 `released`, `Outstanding=false`인지
   확인한다. 첫 조는 그대로 사용한다. 종료된 조는 예전 작업 ID로 재개하지 않는다.
   다시 한 쌍만 연결할 때는 `allocation`을 빼고 최신 세대와 새 ID로 `session`을
   승인한다. 네 대를 다시 함께 배정하려면 두 조의 해제를 확인하고 2번부터 반복한다.

### 1.4 두 조의 대상 교환

격리된 TEST 빌드의 `krasis-cutover`에서만 사용한다. 1.3의 대조용 경로는
입력 권한을 자동으로 받지 않는다. 교환을 시험하려면 처음부터 원래 짝과 새 짝
모두 입력이 허용된 네 기기로 준비한다. 신뢰와 배치가 준비 당시와 달라졌으면
다시 검토한다.

1. 기존 짝의 `group-status`로 네 대의 배정과 세대를 확인한다. 1.3 검토 파일의
   `operation`, `stage`, `revision`, `group.group`, `allocation`은 유지한다.
   `intent`는 `swap`, `group.expected`는 두 Generation 중 큰 값, `group.id`는
   네 대가 공유하는 새 32자리 작업 ID로 설정한다.
2. 네 대의 최상위 `port`를 같은 값 P로 지정한다. 기존 경로와 겹치지 않는
   연속 포트 4개가 필요하다. P와 P+1은 새 짝, P+2와 P+3은 이전 짝이
   배정 순서대로 사용한다. `allocation.port`는 처음 배정한 값을 유지한다.
3. `review.Peer`와 `review.RemoteDisplay`를 새 상대의 인증서 지문과 화면 ID로
   바꾼다. `Send`와 `Receive`에는 `Input`만 참으로 설정한다. 네 화면에 표시되는
   교환 전후 기기 ID를 대조한 뒤 네 곳 모두에서 `swap`을 입력한다.
   `input_starting`은 시작 요청 수락이다. 새 연결과 네 대의 상태를 확인한다.
4. 중단되면 기존 짝의 조회 파일로 `group-status`를 확인한다. 등록된 짝 ID는
   유지한다. 응답의 `ID`는 최초 등록 조이고, 교환 중에는 `AssignedID`가 현재 배정 조다.
   배정된 상대의 지문으로도 조회할 수 있다. `Source`와 `Target`은 현재 배정을 표시한다. 응답이
   없을 때 표시하는 지문은 이 단말이 직접 확인하지 못한 연결 상대다.
   승인값은 재사용하지 않는다. 검토 후 승인 전에 세션이 종료되거나 바뀌어도
   재검토가 필요하다. 미완료 거래는 같은 작업 ID와 배정으로
   네 곳에서 다시 검토한다. `Outstanding`이 남은 채 에이전트가 중단됐다면
   새 입력을 승인하거나 저널을 지우지 않는다.
5. 확정 전 취소는 같은 파일에서 `allocation`을 유지한 채 `intent`만
   `rollback`으로 바꿔 네 곳에서 승인한다. 일반 스키마 복귀와 구분한다.
   `swap_aborted` 확인 후 원래 짝을 쓰려면 현재 세대와 새 ID로 승인한다.
   원래 배정으로 돌아오고 해제까지 확인되면 `--check connect`로 새 검토 파일을
   만들 수 있다. 교환된 상대를 원래 짝의 별칭으로 시작할 수는 없다.
   확정 후 원상 복귀는 별도 `swap`이다. 직전 교환 결과로 `allocation.groups`의
   Target 두 개를 바꾸고 두 Generation을 직전 expected+1로 맞춘다. 새 ID와
   새 expected, 복귀할 상대의 지문과 화면 ID를 사용한다.

역교환을 확정 전에 취소했다면 직전 대상 배정을 유지한다. 다시 역교환할 때는
두 Generation 모두 취소 후 확인한 공통 Floor로 올리고 새 ID를 사용한다.
시작 요청을 보냈더라도 활성 입력이 확인되지 않으면 네 기기의 상태부터
다시 확인한다. 이미 입력 예약에 사용된 거래 ID로 새 세션을 열 수는 없다.
