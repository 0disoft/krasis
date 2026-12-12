# CI

- Status: Experimental
- provider: GitHub Actions
- workflow: `.github/workflows/ci.yml`

## Execution boundary

`main` Runs one Windows job on every push and pull request. The job only has permission to read repository
contents and does not use network service, secret, release, or deployment.

The order is to check the format, create a Windows executable build including `go test ./...`, `go vet`,
`krasis.exe`, and `krasis-agent.exe`, and create a device execution kit. `internal/wininput` connects
Win32 callback `LPARAM`, message structure and syscall buffer with Go pointer, so this package excludes
`unsafeptr` analyzer. The remaining vet analyzers of that package and the default vet analyzer of all
other packages are maintained. This exception is not a proof of memory safety, and the new `unsafe`
boundary must be examined separately for Win32 ABI lifetime, struct layout, and callback scope. The probe
kit includes only experimental `krasis-lab.exe` and `krasis-launcher.exe`, and does not upload unsigned
products `krasis.exe` and `krasis-agent.exe` as distribution artifacts. A successful probe build bundles
the executable file, collection/sequence phase 0·integrity helper, equipment runbook, and build identity
into one zip and uploads it as an artifact name that includes the SHA-256 manifest and commit SHA of each
file.

The peer integration test first connects two `RunSession` s in one process to an actual framed stream to
verify request, grant, input, return revoke, and convergence of both `LOCAL` s. A separate subprocess test
creates a temporary test CA and identity only in the test temp directory and connects the source and
destination test processes via localhost TCP. Both sides must use product `PeerConnection` to perform the
same round trip after passing TLS 1.3 mutual authentication and `krasis/1` ALPN, and both processes must
return a success exit code. Test certificate and private key are not included in the artifact.

The semantic write coordinator test verifies operation serialization, non-execution of canceled waiters,
heartbeat/revoke sequence, heartbeat discarding after revoke, and suppression re-energization after
connection-close-before-cleanup and concurrent source activation. The lifecycle session test verifies that
malformed input and heartbeat do not change runtime outside the coordinator and that malformed control is
cleaned up after connection close. The peer session close-owner test verifies whether the connection is
closed only once at EOF and context cancellation and the original termination cause, Close failure, and
`LOCAL` cleanup results are preserved. The heartbeat timer and actual congestion timeout are not yet in
the CI range.

The optional liveness worker test rejects incorrect interval/timeout relationships, does not create frames
in inactive runtimes, records active session heartbeats, cleanup runtime to `LOCAL` in silent peer
deadlines and heartbeat write failures, coordinates reuse after deadline held input releases and blocked
write cancellations, fresh deadline observation after coordinator waits, and bounded held-input cleanup in
deadline and session cancellation contentions. The observer test counts only successful transmissions and
receptions and verifies that it does not create a gap that exceeds the session boundary. The lifecycle
receive test verifies that the heartbeat that reaches the deadline after acquiring the coordinator updates
`LastObserved` or releases the held input without being recorded in the observer. Actual timer cadence,
congestion, and false timeout during power saving are within the equipment experiment range. A separate
cleanup timeout test verifies that when the coordinator is occupied longer than the time limit, the
operation is not executed, the runtime maintains the existing non-local state, and the return error
includes both the original session fault and `context.DeadlineExceeded`. The cleanup recovery test
verifies that the transient failure converges to `LOCAL` by trying only the token that failed in the first
`ReleaseAll` one more time. If both attempts fail, you must call release exactly twice and keep `FAULT`
and the pressed token.

The agent assembly integration test connects two agent sessions with an actual framed pipe and verifies
source worker ready, boundary intent, suppression after lease grant, normalized input delivery,
destination return intent, source deactivation, and both `LOCAL` cleanup in one path. The test uses the
deterministic port of the same interface instead of the OS hook and `SendInput`, so it does not replace
actual Windows callback and injection verification. The runtime test verifies that immediately after local
return, continuous input from the exact retired session·epoch is drained without injection and other
sessions are rejected. The supervisor test verifies that only connection close errors already owned by the
session error are retried and that independent close failures are maintained by the terminal. A separate
component lifecycle test verifies that if the worker returns an independent `context.Canceled` or
`context.DeadlineExceeded` while the session context is alive, the entire session is canceled immediately
and ends with `LOCAL`. Only worker terminations derived from parent cancellation must preserve the
existing teardown cause.

The supervisor test verifies explicit transition table, exponential backoff cap, retry after acquire
failure, reconnect after `LOCAL` session failure, and immediate suspension of non-local failure. The
terminal path must close the source and connection even in unexpected clean session returns and unsafe
final states, and record the last snapshot as `STOPPED`. Verify that the partial connection returned with
an acquire error is also closed before retry. Overlapping closes between session and supervisor are
delivered only once to the actual transport, and connection or source close failures must be returned with
the original session·shutdown error. The network source test verifies the combination of the listener's
first close error retention and the raw socket's close error after TLS authentication failure. The
integration test opens the actual localhost listener/dial with the role separation identity created by
`peer-credentials` and passes the mTLS and ALPN authentication of both `PeerConnection`. The trust store
test verifies import/list/revoke persistence, corrupt·unknown·trailing·oversized JSON rejection, duplicate
and repeated revoke, permissive directory, process lock contention, atomic replace revision and temporary
cleanup.

The emergency release test verifies modifier press/release, left/right modifier variant, F12 terminator
non-delivery, source suppression release, and worker fault cleanup. The `agent-session` parser and
evidence gate test verifies that explicit live-input acknowledgment, bounded duration, absence of
authentication session, absence of destination input, injection failure, and cursor rollback failure are
not disguised as success. CI does not actually execute hook suppression and `SendInput` interaction.

The `pointer-shadow` unit tests characterize the lost outward X delta when the legacy hook stays at the
edge. They also verify Raw Input relative/absolute packet classification, the Precision Touchpad aggregate
for a zero device handle, and the privacy shape of JSON. Hosted CI does not keep a physical mouse moving
outward at an edge or reproduce the runtime ordering between Raw Input and the hook, so collect a separate
shadow report for each device.

The `wheel-surface` unit test verifies physical/synthetic wheel classification, raw input
vertical/horizontal signed delta, zero-device/tagged-injected aggregation, observed path, and privacy
shape. The hook health sentinel is not the wheel, but the tagged
`MOUSEEVENTF_MOVE|MOUSEEVENTF_MOVE_NOCOALESCE` counterpart `+1/-1` pair, and should only swallow the
tagged `WM_MOUSEMOVE` to avoid contaminating the raw wheel evidence. CLI test verifies sentinel health and
non-sentinel physical move/button interaction with a pass gate. The hosted CI cannot prove the actual
input surface of the gram13 Precision Touchpad or the risk of cursor instantaneous movement when a hook is
missing, so a single device report is required.

The `touchpad-surface` unit test verifies aggregate by pointer message type, `PT_TOUCHPAD`/other/query
failure classification, legacy-only failure, foreground loss, API unsupported, no-overwrite, and privacy
shape. The hosted CI does not reproduce the actual foreground acquisition of the visible window, the
Windows 11 touchpad capability registration results, or the two-finger gesture of the gram13 Precision
Touchpad. Therefore, a separate physical device report is required.

The source capture unit test verifies the signed axis mapping of the window legacy wheel, one queue action
per message, inactive source fault, low-level hook's physical·untagged pass-through and tagged
suppression, combined source/capture activation·rollback·deactivation sequence, bounded command
admission/result timeout, capture/focus evidence sum, and startup readiness gate. v18 additionally
verifies the normal foreground path, thread-input attach only on the first failure, single retry, detach
after success/failure, and the sum of terminal rollback and fallback outcome of detach failure. v19 gives
priority to the normal path even in saved-focus restoration, and symmetrically verifies the preservation
of the single attach/retry/detach and the final restored/failed sum. v20 hides the capture window after an
accurate restore failure and classifies post-hide foreground releases, and verifies whether
recovered/unavailable is non-terminal, and capture-retained and thread detach failures are terminal. The
hosted CI does not reproduce `SetForegroundWindow`, `AttachThreadInput`, actual touchpad delivery of small
edge windows, `WM_ACTIVATE` ordering, and restoration of previous foreground applications on the user's
desktop, so manual gates for both devices are required.

The production mouse source unit test verifies 8-byte buffer alignment, variable-size Raw Input block
traversal and truncation rejection, zero-device relative move, absolute·known tagged move exclusion,
move·button·signed wheel order of one packet, active/inactive/injected hook suppression, and absence of
pointer action duplication. The hosted CI does not prove the actual queue ordering of `GetRawInputData`
and `GetRawInputBuffer`, raw input arrival after hook suppression, 1000Hz queue space, and perceived
pointer quality of the two devices.

The Windows lifecycle test verifies the hidden top-level window monitor's start/close, power·WTS
session·shutdown·display message normalization, first event cancellation, monitor abnormal termination,
guard advance termination, and source-before-guard close-once sequence. Since the hosted runner does not
cause actual Modern Standby, lock screen, or display reconfiguration, the end-to-end evidence from message
reception to actual input cleanup is the scope of equipment testing.

The crash guard protocol test verifies prepare ACK before down, distinction of duplicate prepares, cancel
ACK with clear no injection, release ACK after up, reverse cleanup, malformed frame and release failure.
In the separate subprocess test, after receiving a readiness signal from the parent test process that
prepared the token for the guard, only the parent is forcibly terminated, and bounded polling is used to
check whether the guard that received the pipe EOF independently records the recovery marker. Markers only
have normalized types and codes for testing purposes and are not preserved as artifacts or product
reports. A separate hung-helper test replaces the 2 second product timeout with a short test timeout using
a guard that reads the command and does not ACK, and checks whether the parent returns IPC failure and
terminates the helper. The guard child test verifies whether strict JSON evidence is written as no-replace
after normal disarm ACK and before the process terminates. The guard report checker does not pass the
parent EOF without an actual release, dirty/mismatched build, unknown field, invalid count and normal
disarm recovery.

The cursor entry compensation test verifies whether rollback is called when an inbound grant or grant
frame write fails after prepare, whether only successful grants are committed, and whether the snapshot is
not overwritten if the current cursor has already moved from the entry coordinates. The Windows API mock
verifies ordering, but does not prove competition with an actual physical mouse.

The agent report checker test includes strict JSON decoding, two file cardinality, alias pair by location,
listener/connect role, opposite edge, clean same build, same duration/heartbeat interval/peer timeout,
minimum heartbeat transmission/reception/same-session gap evidence and maximum gap smaller than timeout,
both passes, start/normal end of crash guard, clean end and event/rearm of lifecycle monitor. Absence,
guard report device/build/zero-recovery in the same directory, complementary source/destination evidence,
injection failure 0 case, and cursor rollback classification total are verified. Control-flow stage
preservation, stage failure·not-ready drop rejection, structured failure count sum, and stable triple are
also verified. source/destination action, injection failure, cursor rollback, control-flow, and `uint64`
overflow of the failure count are verified with separate failure evidence. The entire path, session
identifier or raw input is not copied to the checker output.

Windows `cmd/krasis-lab` integrated smoke actually builds a temporary `krasis-lab.exe` from the current
source and runs it as a subprocess. Normal `agent-session-check/v18`, physical·composite·active Raw·window
wheel source pipeline and capture/focus lifecycle·foreground/focus-restore fallback outcome·post-hide
focus release·source queue stay·destination disposition·rejection reason sum·focus restoration failure
cause sum, local interaction admission, commit/abort control-flow and structured failure evidence,
injection failure, cursor rollback sum inconsistency and failure, normal Verify `phase0-check/v17` and
recursively check all JSON output to ensure that token code, pointer coordinates·delta,
session·epoch·lease, address, and certificate identification fields do not appear.

The control-flow unit test verifies that the four categories of boundary admission, local menu are blocked
before identity creation and request, semantic request/grant/entry write order, source and capture
activation steps, and local connection interrupt cause are not obscured by subsequent peer read errors.
This aggregate test does not verify generational traces or actual Wi-Fi ordering.

The source session unit test verifies that the blocking `Interrupt` does not stop the parent by exceeding
the cleanup deadline, and the source input thread join classifies the hung child as bounded `thread-join`
failure. The return boundary test verifies rejection if the rearm distance is less than or equal to the
cursor entry inset or greater than the current screen width. The capture window lifecycle test verifies
that the focus result of failed activation cleanup before acquiring the foreground is not mixed with the
successful activation/deactivation evidence. The fallback test verifies the structure of increasing only
the aggregate outcome without saving the attach/detach target ID itself in the report.

The Phase 0 checker test verifies whether both device pairs from different dates can be combined with the
same build, duration, and liveness policy, and whether there is a parent-EOF recovery of each of the four
aliases once. It does not require simultaneous execution of four devices or the same collection timestamp,
and is rejected if the policies between locations are different.

The subprocess fault test forces the destination process to terminate in the active session, then checks
whether the source process observes connection failure, releases suppression, and terminates successfully
with `LOCAL`. In the opposite direction, after delivering the actual key-down to the destination, force
terminate the source process, and then check whether the destination executes the key release to the
adapter and terminates successfully with `LOCAL`. Only non-zero exits of processes explicitly terminated
by the parent test are allowed as expected results.

The reconnection integration test verifies that the same source and destination runtime terminates the
first session with `LOCAL` and then completes the second request, grant, input, and revoke round trip with
a new session ID and epoch. A separate stale-input test injects the envelope of the first session into the
framed stream of the second active session and verifies that the destination input port does not execute
the corresponding action and that the runtime converges to fail-safe `LOCAL` after fault cleanup of both
session goroutines is completed.

Checkout, Go setup, and artifact upload actions are fixed by the reviewed commit SHA, not by tag. The Go
version uses the language floor of `go.mod` and turns off the setup action cache in the current module
without dependencies.

## What CI does not prove

The hosted runner does not represent the actual user's interactive desktop input device and your target
laptop. The subprocess peer test also verifies only the normal connection of localhost and does not prove
public Wi-Fi, firewall, packet loss, power saving, forced process termination, or actual delay of the two
devices. Therefore, `diagnose`, low-level hooks `capture`, `SendInput` selftest and `probe` are not
executed in CI. This operation is verified with separate smoke and reports for each device in the target
Windows session.

## Failure policy

- If any of format, test, vet or build fails, no artifact is created.
- The entire Go test must finish within 3 minutes, and timeouts are treated as test failures that leave
  behind package and goroutine stacks.
- An artifact is not a distribution or signed release, but rather an experimental probe kit for delivering
  the same commit to manual instrument testing.
- Whether to specify the required check for branch protection is still `UNDECIDED` in the repository
  settings.

## Local response

Local verification is owned by mustflow's `krasis_go_format`, `krasis_go_test`, `krasis_go_vet`, and
`krasis_go_build_lab` intents. The actual input smoke is divided into `krasis_lab_diagnose_smoke`,
`krasis_lab_capture_smoke`, `krasis_lab_selftest_inject_smoke`, `krasis_lab_stress_selftest_smoke`,
`krasis_lab_probe_smoke`, and `krasis_lab_guided_probe_smoke`. For package parity,
`krasis_probe_kit_package_smoke` checks checksum and build metadata.

## Remaining risk

You must check whether GitHub actually accepts the workflow and succeeds on the `windows-latest` image
with the first run after push. Hosted image and action runtime changes are not completely removed with
just the commit SHA pin.
