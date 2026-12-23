# Runtime flow

- Status: Draft

## Start

1. A single agent instance reads local identity, trusted peers, and settings.
2. Start the Windows or Linux X11 input adapter and local projection API.
3. If there is no connection or peer authentication is not completed, `LOCAL` is maintained.

Linux X11 user session backend follows [ADR 0073](../adr/0073-linux-x11-user-session-backend.md). The connection, PIN, lease, and input ACK sequence is the same as on Windows. Only native I/O is
selected per platform. The Linux agent uses XDG paths and one instance per user. An independent crash
guard recovers held input. Successful X11 validation does not establish native Wayland support.

When g478 opens the peer's management window, it checks the agent and the generation and revision in the
launch record. If there is a mismatch, only the exact same build is fully verified and executed in the local
peer-update staging. Receiving permissions are checked again immediately before execution, and
metadata/EXE writing/replacement and folder name changes are blocked until execution is complete. The new
UI goes through the existing handover and startup success registration, and does not replace the current
window's `window_ready` due to the preparation report of the previous version of the window.

## Screen-edge handoff

g548 separates fresh login admission from diagnostic file persistence. The
serialized console reader publishes an immutable, bounded latest observation;
the existing policy recorder and final service record persist it. A successful
observation retains an unpublished failure, failed persistence is retried on the
next policy record, and an old console failure cannot overwrite a subsequently
saved worker failure. Console observation never waits for the persistence mutex.
No cached observation authorizes input: WTS queries, login-owner retirement,
post-retirement session rechecks and process/image authentication remain fresh.
The diagnostic file can lag until the next policy pass; abrupt process death can
lose a pending snapshot, just as for the existing source-exit snapshot.

KRDA (version 10) appends 16 bounded local diagnostic bytes to KRD9. Service
readiness indices 5 and 6 measure login-gate mutex wait and total fresh console
query duration (including a required post-retirement recheck). They are sub-spans
of index 1, login admission, not additive stages. KRD1--KRD9 lengths remain
unchanged; the reader consumes exactly the versioned receipt and rejects unknown
sub-stage/reserved bits. No peer network protocol or authority rule changes.

KRDC (version 12) appends four bytes to KRDB for the release-only child's
elapsed startup before installation validation. It is diagnostic data relayed
through the worker and service; legacy READY lengths and admission rules are
unchanged.

The native input dispatcher bounds its fresh service-proof wait to one second
and the original caller deadline minus min(250ms, 25% of its initial remaining
budget). Desktop acquisition consumes that same budget. A still-pending service
proof returns a negative NOT_APPLIED ACK and permanently fences that serial
dispatcher; its late result cannot run input, create another query, mutate the
returned timing vector or authorize another command. Authority.Close still
joins any admitted native query before releasing its handles, and exact child,
IPC and job retirement still precede release recovery or replacement. This
separates a bounded negative response from mandatory native retirement; it
does not claim cancellation of an uncooperative Windows call or SendInput.
The existing fixed failed-ACK phase carries native_service_wait through the
native child and journal to the product log. A missing/malformed ACK remains
OUTCOME_UNKNOWN and is never retried. Normal successful ACK framing is unchanged.

The g504 B failure at 2026-10-31 08:30:52 UTC observed a 4.173s dispatch and
3.263s ACK-prefix wait without worker-stage evidence. Agent GC-trail samples
continued at approximately 100ms intervals. These observations locate the
missing reply but do not prove the native service query, desktop check or
SendInput as the original blocking OS operation. The bounded service-proof
wait is a reproduced code defect, not a retrospective attribution of that event.

g504 measures full-image file reads and SHA256 computation separately. KRD9
adds exactly 36 diagnostic bytes (journal, input child and release child) to
KRD8, including backend 1 (Go) or 2 (Windows CNG). The same bounded startup read
and fresh heartbeat remain mandatory; malformed framing is rejected and invalid
numeric diagnostics are discarded after consuming their fixed payload. Older
readiness envelopes remain readable; the network protocol is unchanged.

The existing whole-file SHA256 verifier retains its 256KiB buffer, 64MiB image
bound, growth/EOF check, constant-time comparison and write/delete-excluding
image pin. On Windows amd64 without AVX, a fresh fixed CNG SHA256 object replaces
Go's generic SHA256 block loop. CPUs with AVX and other platforms retain Go
SHA256. This reflects the selected Go runtime's requirement for AVX on both its
amd64 accelerated SHA256 paths. Every CNG create/write/finish/destroy failure
rejects verification; all initialized objects are destroyed, including after
read/digest failures. No verified bytes, hash result, service/agent proof or
input authority are cached or transferred by this change. CPU applicability and
the B laptop's resulting latency must be established from the new diagnostics,
not inferred from a local purego benchmark. Installation/self validation also
contains directory/ACL/token work beyond these two hash spans.

g503 records native input/release startup separately. Each fully authenticated
ordinary native child emits one fixed local startup envelope before its initial
heartbeat. Five child-local durations cover installation/self validation,
service authentication plus image adoption, agent authentication, parent
validation, and initial desktop entry. The heartbeat retains fresh authority and
the diagnostic read shares its original 2s budget; neither operation injects
input. The journal carries both child vectors through optional KRD8 diagnostics.
These child spans can overlap preparation and the journal's remaining readiness;
they must not be added to those containing spans. OS loading before Go entry is
not measured by the installation/self duration. Numeric diagnostics neither
authorize input nor certify native retirement; malformed framing still rejects
startup. Fixed login and direct/portable fixture protocols are unchanged.

For ordinary Protected Input, the installed service verifies the executable
with SHA-256 and keeps its write/delete-excluding file handle for the service
lifetime. It duplicates that handle into the exact prepared console process
after checking the control pipe's client PID. The console checks the pipe owner
against the configured running SCM service before reading the duplicated
handle. It reopens the fixed, ACL-checked image and matches the live file
identity while the duplicate still prevents writes and replacement. Native
input and release children receive the same proof at binding and also verify
their launch parent's identity. Service, agent, lease, desktop and heartbeat
checks still gate input. Image validation timing in these workers measures the
metadata and file-identity checks. Their image hash diagnostics are absent
because the service already hashed the pinned file.

A clean ordinary input lease retirement also grants one delayed unbound
preparation opportunity, anchored 3s after that retirement. This targets the
observed 3-5s local pause: waiting for fresh outward movement left native
construction on the next entry. A still-live initial spare is retained until
its exact original 3s expiry; replacement waits for confirmed retirement.
One candidate/builder and the 2s launch cooldown are shared with real hints.
An actual input take, accepted replacement hint, shutdown, cancellation, expired
lease or known cleanup failure cancels/fences the opportunity. Passive cursor
presentation alone does not cancel it. It is consumed before one asynchronous
build and never schedules a second replacement or a periodic idle loop. It
transfers no agent handles, journal or input authority. A return that is never
followed by another entry may therefore pay for one unused three-process set;
longer idle still falls back to movement-driven preparation. Fixed child expiry,
fresh native checks, proof/query slot bounds and no-replay policy are unchanged.

g502 separates optional preparation demand from the serial input/presentation
endpoint with the fixed local `Krasis.Preparation.v1` pipe. It authenticates the
exact installed agent and service, repeats fresh request/receipt authority and
the existing login admission gate, and accepts only the fixed preparation
envelope. Input, capture and presentation leases are rejected without an ACK.
The installed agent can request an unbound spare while its passive cursor owner
remains alive. Actual entry still joins that cursor's exact retirement first.

Both endpoints share one mutex-protected candidate/builder and a single 2s
launch cooldown. Authentication and active input do not own that mutex. A fresh
hint harvests a completed builder even while presentation occupies the input
endpoint. Admission joins and transfers the exact candidate atomically, including
a hint arriving during login admission. Cleanup uncertainty is sticky across
endpoints; service shutdown cancels and joins both endpoints before closing the
shared builder and installation pins. The fixed 3s candidate expiry, three-process
job, one active plus one speculative set, native proof slots, fresh input proofs
and no-replay policy remain unchanged. There is no periodic idle refresh.

1. The Windows adapter detects the boundary intent.
2. The application checks whether the destination connection, session, and control rights are available.
3. Confirms that the destination is ready to receive.
4. After the source becomes `OUTBOUND_ACTIVE` and the destination becomes `INBOUND_ACTIVE`, input delivery
   begins.
5. A reverse boundary transition creates a new control using the same procedure.

The destination's cursor entry remembers the coordinates before moving to `PrepareEntry` behind the return
detector arm and the actual entry coordinates. `CommitEntry` must be successful when both inbound runtime
grant and grant frame write are successful. If it fails before then, `RollbackEntry` is called in bounded
cleanup that does not inherit cancellation, and the previous coordinates are restored only if the current
cursor remains at the confirmed entry coordinates. Cursors that have already been moved will not be
overwritten by old snapshots.

Starting from g544, the vertical position at the moment of crossing the horizontal boundary is transmitted
as `EdgeHeight`. `0` has no coordinate information, and `1..65536` is the normalized ratio from the top to
the bottom of the screen. Even if the resolution and DPI of the destination are different, it is converted
to `top + round((heightAnchor-1)*(screenHeight-1)/65535)`. Windows maintains X/Y of the existing hook
coordinates as an atomic snapshot, and Linux uses the existing X11 location sample. No cursor inquiry or
RPC is added for each movement, and coordinates and lease permissions are not included in the preparation
hint.

When product endpoints negotiate the `krasis/1.height` ALPN or its flow variant, the 4-byte height field is sent to
control v5 of lease request/revoke. Previous peers use the existing v3 lease format by negotiating with
`krasis/1.prepare` or `krasis/1`. Preparation hint v4 remains the same. Truncated payloads, out-of-range
heights, and other command heights are rejected. Existing requests without coordinates maintain the
existing central placement and return operation.

Starting with g669, desktop v1 input sessions offer `krasis/1.flow/` followed by the full
preferred ALPN name, then the original protocol list. The prefix preserves the underlying layout,
overlap, cursor height and input preparation rules. Both peers must select the flow variant before
heartbeat payload byte 3 may use bit 0 as a queue pressure hint. All other reserved bits remain
invalid. Legacy and workspace v2 streams retain their existing formats.

The receiver raises the hint at 16 occupied slots and clears it at 8. Only a heartbeat admitted
on the current active lease can change sender pacing. Under pressure the sender allows up to
4 ms for adjacent pointer moves to merge before claiming a pending move. Any separately
queued action wakes it. The hint expires after 500 ms and cannot grant input authority.
Each of the 64 receive slots can hold a batch of up to 64 contiguous pointer moves. At pressure
the slot may also hold two following discrete inputs from that same session and epoch. Each
discrete input is dispatched and validated separately in sequence. No motion crosses an edge.
If no slot becomes available within 100 ms of saturation, the input owner still cancels and
joins cleanup. See the [load replay](../engineering/g667-load-replay.md#receiver-stall-check).

Starting with g670, the serialized writer reuses the plain heartbeat encoding for the
current session. It still checks lease authority and expiry on each pulse. Pressure-marked
frames use a private copy because the reader consumes that flag. The Wayland receiver
reuses one command buffer and one 500 ms acknowledgement timer under its command gate.
It still waits for each acknowledgement before accepting the next command.

Optional source observations and credit receipts together may occupy at most two of
the three restricted native proof slots. This leaves capacity for a mandatory proof
while retaining the fourth slot for presence. Waiting uses the original deadline, and
native work retains its reservations through retirement. Windows priority policy stays
at one step above normal for eligible input owners. No GUI or agent promotion is added.

Starting with g671, v1 desktop peers offer `krasis/1.check/` plus the preferred
layout ahead of the g669 flow variant. The check variant includes flow support.
A mixed connection falls back to the previous common protocol and timeout behavior.
The workspace v2 wire format is unchanged.

With the check variant and the desktop 250 ms pulse, the ticker classifies active
leases as normal, delayed, confirming or expired. Only verified progress counts.
A local wakeup at least one interval late is a delay sample, never multiple
missed remote observations. A gap of 500 ms indicates delay. After a slow
receipt or local wakeup, four timely progress samples clear the delay history.
At 750 ms of silence the sender enters confirmation. During confirmation or
recent delay it may send every 125 ms. These signals cannot diagnose which
endpoint stalled. The independent two-second watchdog is unchanged.

After repeated confirmation of the same silent inbound watch, the receiver can
return input at 1.75 s, before hard expiry. It seals the exact watch under the
input owner, releases held keys and buttons, and sends the ordinary ordered
revoke. Newer progress cancels this decision. A transport-only check follows
the revoke. In a heartbeat frame its payload is version 1, length 16, request
or response byte (1 or 2), zero flags and a random 16-byte token. The ordered
dispatcher echoes the request token after processing the preceding revoke.
Neither message grants or renews input. A matching reply within 500 ms keeps
the stream usable for a **fresh** lease. A failed revoke, malformed reply,
unanswered check or hard expiry closes the session. Outbound silence alone
cannot initiate an inbound return. Reverting either endpoint disables checks
on the next negotiation.

Starting with g672, the resident agent shares a background work signal with
the management workers. CPU at 95% or higher, input queue depth of 16 or
more, input waits of at least 30 ms, or heartbeat timer lateness of at least
100 ms trigger a two-second local hold refreshed during continuing load.
The heartbeat gap signal also clears after four steady receipts, including
the accelerated 125 ms cadence. Neither signal changes lease authority.

While busy, resumable file control keeps polling and submits data on alternate
successful rounds. Existing stable-reply checks still gate acceleration.
Large clipboard streams pass through 128 KiB slices with a cancellable 2 ms
pause between slices under pressure. Transfer deadlines, size checks and
atomic publication remain in force. Routine runtime summaries can combine
up to three one-minute windows. Failure trails and shutdown flushes bypass
this delay.

The local authenticated `/v1/update` request accepts `BACKGROUND_STATUS`
with no peer, directory, ID or desktop data. The existing result code is
`busy` or `ok`. On Windows a busy periodic release check retries in 30 s.
Unsupported agents retain normal scheduling. Manual requests stay independent.
Ubuntu APT idle notifications and planned session pauses must pass the load
check alongside their existing readiness checks. Reverting g672 restores the
previous pacing and update schedule without data migration.

Starting with g673, a confirmed capture stall can restart input on the same
authenticated transport. The Windows local hook fences idle capture before
cancelling all three native owners. All three must join without cleanup errors.
Installed capture retains its desktop epoch checks and authenticated retirement
path. Unplanned retirements are limited to two replacements per 30 seconds.
A third retirement returns to the session supervisor for full recovery.

The Wayland launcher opts into main-loop progress messages every 500 ms while
enabled. Monitoring starts with the first message so older helpers still work.
Two seconds of silence initiates pause. A pending grant keeps its own deadline.
A pause acknowledgement with no held input permits reuse of the approved portal.
An acknowledged pause with held input requires a new connection. Missing cleanup
evidence prevents automatic replacement. An active outbound generation must
complete its ordinary local return before replacement. Input resumes with a
fresh grant on the next crossing. No captured actions are replayed.

Starting with g674, the network supervisor caps transient acquisition waits
at 750 ms for 30 seconds after the first lost connection or a stable session.
An expiring load indication can shorten the existing wait to as little as
50 ms. Online signals interrupt that same wait. Link-down, access and identity
failures keep their slow policy. Repeated short sessions retain their own
backoff. The supervisor still requires verified cleanup and local control.

The first retry on the same path prefers the last successful saved primary
over an older workspace hint. After a path change, discovery can start after
25 ms and the first primary TCP attempt has 1.5 seconds. Later attempts use
the ordinary timeout. Lookup may overlap TCP, while authentication and address
commits remain serial. Rolling back restores previous pacing and status V6
without changing saved placement, trust or workspace data.

In natural reversion, the receiver puts the current Y that has reached the boundary into revoke. After
checking the exact outbound session/lease/epoch, the starting side only changes the vertical position
within the existing capture deactivation command. Windows location changes are performed by the same
protected worker/native desktop owner, and there is no additional RPC. stale/inbound Location is not
applied to revoke, abort, planned retirement, shutdown, and desktop replacement. Height is metadata for
display purposes only and does not replace lease authentication, input validation, or cursor entry
rollback.

g545 preserves this optional capability throughout product disconnect wrapper → supervisor wrapper →
session evidence wrapper. Each wrapper carries the negotiation result of the actual child connection, and
does not promote a previous connection without a method or a false response to true. g544 missed this
delivery in the previous two wrappers, so even the latest peers reverted to v3 messages without height.
Instead of calling only the helper, regression verification checks the height of the lease request
recorded after passing through the actual `RunSession` and supervisor wrapper.

When control is returned, cursor hiding of destination posts snapshot and show to the same message queue
of the native owning thread, in that order. show only posts after the revoke transmission is successful.
The peer thread does not wait for the snapshot, and does not abandon the hidden request just for the 20ms
delay. The latest request ID, input generation, checks the current desktop and coordinates, so the actual
input during the previous request or return cannot hide the cursor later. Movement reports, such as
already hidden boundary coordinates, remain hidden, and movements, clicks, wheel, keystrokes or new
entries with different coordinates restore the cursor. Tagged co-ordinate reporting does not perform
native processing and therefore does not add desktop hits. Even if a movement report of the same
coordinates arrives between snapshot and show, if there is already a valid snapshot of the current
generation, the pending hide is maintained. Input, coordinate change, click/key input and replaced
snapshot before the snapshot cancel the pending hiding.

Protection Capture's execution/boundary authentication queries independent read-only certificates of
services and agents in parallel within the same 1 second budget. Both calls must return and both succeed
to execute. A new proof is obtained each time, and reserved slots for resource ownership, concurrent
execution limit, and survival verification of native queries remaining after a failed proof or expiration
are maintained.

If the command desktop of a protected capture has completed checking for new permissions just before
execution, the additional preflight check is skipped only once in the capture within the command's OS
thread and callback. The marker is removed when the callback returns, and is not applied to subsequent
calls to cancellation, other threads, second use, or saved activation. Desktop validation of the capture
owning thread and confirmation of new permissions after activation are performed as is. Custom border and
screen placement checks are maintained both before and after activation and do not cache permission
proofs.

The g482's protected capture stores input that occurs after suppression begins in the existing
bounded/coalescing queue. The sender is released only after the native activation and post-authorization
checks are successful and the actual completion ACK is written to the pipe. Queued input does not occupy
the activation's authentication query or response pipe. Checking the new permissions of each input and
rechecking the generation immediately before transmission are maintained, and failed, canceled, or
replaced activations do not emit input. This wait does not block input callbacks or heartbeat responses
and preserves the existing queue size, movement sums, and key/button order.

Pre-preparation hints can wait at a separate transmission gate in TLS even if they pass through the
semantic coordinator. g483 discards only untransmitted hints specified by transport as
cancellation/expiration of the `admission` stage and maintains the session. Do not resend the same hint or
grant input permission. Errors where it is unclear whether transmission has started, failure to set
deadline, and failure to actually write TLS continue to terminate the connection and do not hide partial
transmission.

g484's input worker heartbeat checks for proof of new process survival in a separate maintenance query
outside of the transport lock. Queries that have not yet been sent are stopped in 1 second, and the
native query handle is held by the existing bounded owner until completion. Input channels are not
discarded simply because the query expires, and they do not compete with new authority/presence checks of
actual input. Immediately before transmission, channel disposal, lease expiration, and recent ACK are
rechecked within the lock. The existing 2 second limit for viewing and transmission combined will not be
increased. ACK loss or mismatch of the transmitted request, confirmed owner failure, and input permission
failure are still subject to session termination, and the input permission or lease time is not extended
by heartbeat.

g489 stores the request transmission start time of the matching success ACK as the standard for recent
survival confirmation. Since the worker can update the idle deadline immediately after writing the ACK,
the time when the agent processed the ACK late cannot be used as the standard for the worker deadline. If
more than 250ms has passed since the start of the request, the maintenance heartbeat is not omitted.
Omitting duplicate transmission of fast ACKs, rechecking before and after locking, existing 2 second idle
deadline and lease expiration are maintained, and this time is not updated for failed, inconsistent, or
lost ACKs.

The protection capture auxiliary monitoring of g496 uses only a limited number of 3 inquiry slots out of
the total 4 inquiry slots. The 1 slots for checking the service/agent survival of the actually transmitted
heartbeat are not occupied by auxiliary monitoring. A sample is discarded only if the secondary monitor
exhausts its capacity before starting the native query. It is not recorded as a success·ACK·lifetime
update, and after the query starts, expiration, owner rejection, channel termination and mixed errors
continue to fail. The deadline for checking/receiving the authority of the actual command and the handle
retention until completion of the native query are maintained. If a callback progress monitoring error and
a specific hook/raw/window/desktop termination error are present together, the closed operation code of
the latter and the Windows code of the error branch are left in the final report. The progress monitoring
error itself and the determination of whether or not to recover are kept in the original error tree.

The source watchdog also owns a separate per-channel query lane. Reserving global
capacity alone does not prevent a mandatory heartbeat from waiting behind the
same channel's background query. Both lanes obtain fresh pinned-owner checks;
neither can reuse the other's result. Watchdogs still consume restricted capacity
and retain the existing one-second deadline. Close, cancellation and final source
retirement include all four lanes and retain native handles until every submitted
query actually returns. No input authority, idle deadline or process limit changes.

If the input worker terminates before READY, the service distinguishes between READY and FINAL reporting.
Only reports in which the input processing count/recovery journal is empty and the native owner and
correct Job/process have been confirmed are forwarded to the agent. The agent does not use this as an
input permission and rejects the lease. Report loss, amputation, different worker types, and recovery
uncertainty continue to be treated as failures. Prepared unbound children must also be cleaned up before
final reporting.

The startup of the input native worker and the manual cursor presentation also parallelly query the new
proof of the service/agent in `authorizeWorkerOwners` within the same 1 second. The shorter timeout of
the caller and lease takes precedence, and the worker is started only after both calls have joined and
succeeded. Failure, cancellation, or expiration on one side will continue to refuse execution, and the
handle of the native query in progress will be maintained by the existing owner until the query is
completed.

The input service non-blockingly reclaims only the preparation work completed before or after accepting
the request. Even if a worker is completed or expired while waiting for a request, it is recovered before
processing the next authenticated preparation hint, so a completed builder does not block replacement
preparation. Incomplete tasks are joined upon actual lease entry, and cleanup failures also close the
authenticated channel and propagate as a recovery failure. g490 sets the ready candidate lifetime to 3
seconds and keeps it longer than the hint update interval of 2.1 second. Even if a new hint is received,
if the candidate life remaining is more than 750ms, it is not replaced. Do not extend the original
expiration timer or prepare periodically while idle.

After passing the actual READY of the input or manual cursor lease to the agent, at most one unbound set
for the next input is prepared asynchronously. Overlaps active input time with console/native
input/release preparation, but does not pass current lease, epoch, agent handle, or input journal to the
spare set. The active set and spare set each belong to a separate 3-process Job, and a total of up to 6
processes temporarily exist. g491 matches the prepared-age upper limit of startup diagnosis with the
lifespan of 3 seconds. Detailed measurements of normal candidates that are 2~3 seconds old will not be
missed due to previous 2 second inspections, and expired diagnostics will continue to be discarded and not
used for lease approval or input authority. Even if the reserve candidate expires after 3 seconds, it will
not be periodically regenerated during the active lease. Once normal input is completed and the correct
existing owner is cleaned up, the completed preparation results are retrieved, live candidates are reused,
and expired candidates are replaced once after confirmation of completion. Incomplete builders overlap
with the next request authentication, and failure to clean up the preliminary set blocks the next entry.
After initial entry and long idle times, creation costs still remain.

State changes are determined only in the `internal/control` transition table. The effects returned by the
table are executed by the application in order, and success or failure events are returned to the state
machine. The current implementation includes a pure transition core, authenticated peer transport, a Win32
source combining raw input and low-level hooks, and a `SendInput`-based Win32 destination adapter.

Input received from the active inbound lease passes through the `InputStream` gate before execution. If
the session, epoch, or even the exact next sequence does not match, the payload is not executed and goes
to `FAULT_DETECTED` cleanup. Even if the streams and lease sessions are different or input that does not
match the lease direction is received in a non-local state, the same fail-safe processing is performed.
Reconnection starts at a new session and epoch, sequence `1`.

The application coordinator executes the effects returned by the transition in order. If one effect fails,
the remaining effects in the same cleanup bundle continue to be tried. If the activation or cleanup effect
fails, it returns to `FAULT_DETECTED`, and if `ReleaseAll` succeeds, `RELEASE_ALL_SUCCEEDED` is applied
and converges to `LOCAL`. If `RESUME_LOCAL` fails, `RELEASE_ALL_FAILED` is applied to maintain the
recovery state with `FAULT` without infinite repetition in the same call.

The heartbeat deadline is provided by the caller. Expired current-session liveness passes `FAULT_DETECTED`
to the above coordinator, and does not create state or effects on sessions that are still alive. Even in
cases where the liveness judgment is unreliable, such as session mismatch, time moving backwards, or
incorrect timeout, the active lease is not maintained and is sent to the same cleanup path. The receiving
heartbeat first checks the existing deadline with local observations read after obtaining the coordinator.
Sessions that have already reached the timeout are not updated to a late frame or included in the received
evidence, but the held input is released and converged to `LOCAL`.

According to ADR 0071, the liveness of the current inbound input is also updated after verification of
action·session·epoch·sequence and successful injection. After acquiring the runtime owner, the existing
deadline is first checked, and the local observation time before the injection starts is preserved to
avoid obtaining a new budget due to slow injection completion. The atomic lease watchdog also uses the
same monotonic time before injection starts. Invalid·expired·failed input and retired drain are not
survival grounds.

A late heartbeat from a retired inbound session that exactly matches the destination's local return
tombstone is drained rather than promoted to an error in `LOCAL`. This drain does not re-enable liveness
or update observations and the runtime remains `LOCAL`. Inconsistencies between the heartbeat and
tombstone identity of other sessions are continuously treated as errors, preventing stale sessions from
reviving the local runtime.

## Failures and Terminations

1. Stops suppressing and forwarding further input.
2. Revokes an active lease.
3. Perform `ReleaseAll` for `PressedState` of destination.
4. Close the connection with the input adapter.
5. Make both states `LOCAL`.

In connection recovery where the order cannot be determined, undelivered input is not played. GUI
termination is not the same as agent termination, and agent termination requests must go through the above
safe termination procedure.

The process owner of Phase 0 `agent-session` also owns the Windows lifecycle monitor, connection source,
and crash guard of the hidden top-level window. The first event of suspend, resume, session
lock/disconnect, logoff, shutdown, and display change is terminal cancellation and does not resume the
existing session. After supervisor cleanup is completed, close source, crash guard, and monitor in that
order and perform diagnostics and explicit rearm again on the next run. Unexpected termination of the
monitor itself is also a fail-closed failure.

The current application implementation targets in-memory snapshot and injected adapter port.
`SessionRuntime` performs lease transition, input sequence approval, pressed-state change, actual
key/button injection, and injection failure cleanup in one serial critical section. Heartbeat observation
and expiration determination also go through the same owner.

Normalized pointer moves and wheel actions also pass through the same sequence and owner boundaries.
Action format errors or adapter injection failures do not replay the payload and converge to a session
fault cleanup.

The Win32 destination adapter injects keyboard scan-code down/up, left/right/middle/X1/X2 button down/up,
relative pointer move and vertical/horizontal wheel into `SendInput`. If both wheel axes are in one
action, they are sent as one batch in vertical and then horizontal order. Adapter errors have certainty of
`NOT_APPLIED`, `PARTIALLY_APPLIED`, and `OUTCOME_UNKNOWN`. Cancellation before call and zero insertion
roll back only the new press journal, and partial/unknown results and repeated presses of existing tokens
maintain the cleanup owner. Releases are removed from the journal only after the actual up is successful.
The Phase 0 report only records failure certainty and cursor rollback results as an aggregate count, and
does not pass if there is a failure or the rollback classification sum does not match. A Krasis tag is
included in the synthetic input, but the security decision must be made using not a single tag but the
Windows injected flag and the current session direction.

Lab self-test's tagged `+1/-1` relative movement is a probe that verifies whether the two injections
return to the hook, and does not assume that the two deltas are exactly offset in coordinates due to
Windows pointer acceleration and pixel rounding. If there are any coordinates left after the two events,
restore the starting coordinates with `SetCursorPos` and check the results. This recovery is only used for
explicit bounded self-tests and is not used for the product's general pointer delivery path.

lab `touchpad-surface` is a separate diagnosis outside of the production input owner. Windows registers
the 11 visible foreground window as touchpad-capable and observes the `PT_TOUCHPAD` classification and
legacy wheel of `WM_POINTER` as an aggregate, but does not connect to suppression, source queue, transport
and destination injection. The basic conversion path is not broken by passing the pointer message to
`DefWindowProc`, and the device of the legacy wheel observed in the process or the cause of conversion is
not determined. Based on this diagnosis result and actual gram13 observation, ADR 0023 changes the wheel
owner of the active source to the foreground touchpad-capable window, and the diagnosis command itself
does not connect to the production source queue or transport.

The source keyboard mapper changes the scan code and extended flag of the physical keyboard hook into a
canonical key code. The mouse's relative movement and button create normalized actions in the order of
move and button in one `RAWMOUSE` packet, and the zero device handle of the Precision Touchpad is also
accepted as a normal packet. vertical/horizontal wheel is not created from Raw Input. In active outbound,
the touchpad-capable foreground capture window normalizes only `WM_MOUSEWHEEL` and `WM_MOUSEHWHEEL`
received after converting `DefWindowProc` into signed delta payload. The physical/untagged synthesized
wheel of the low-level hook passes through the window after observing the aggregate and only swallows the
Krasis/self-test tag wheel. Capture foreground activation uses normal `SetForegroundWindow` and immediate
verification first. Only if this route is rejected or validation is lost, briefly attach the capture
thread and the current foreground thread, retry once, and always detach. If any step fails, capture is not
activated and converges to abort/rollback of ADR 0027. Return deactivation also uses normal saved-focus
restoration first, attaches the capture thread and saved-focus window thread only for rejection or loss of
verification, retries once, and always detaches. If accurate restoration fails, hide the capture window
and check the foreground release. Recovered/unavailable results where capture is placed in the foreground
are left as degraded evidence and the session is maintained, and only hidden capture retention and thread
detach failures are terminal. In the short period when foreground ownership is lost while capture is
active, it is fail-safe with a low-level hook mapper and soon terminates the session with source-hook
failure. Raw Input wheel flag updates only the active-session diagnostic aggregate and does not have
suppression, mapping, or send ownership. The screen coordinates of the mouse hook are only used to observe
the border position and place a small capture window, and do not make the coordinate difference into a
remote delta. Hook events with Krasis or self-test tags and known tagged Raw Input are not retransmitted.

A source session places a fixed-capacity queue between the input owner thread and a single network sender.
Keyboard and Raw Input actions are non-blocking enqueued into the current outbound generation, and the
sender preserves the order of actions. Discrete keyboard suppression is applied only when the
corresponding action offer is successful. Since mouse cannot atomically bind raw input reception and hook
callback, it first suppresses the physical hook event in the active generation and offers the raw input
action separately. If a raw read, parse or queue fails, suppression and generation are discarded without
guessing or replaying delivery. Sender failure or cancellation performs connection close interrupt, sender
join, and runtime fault cleanup all within one bounded cleanup deadline. Even if the `Close` or cleanup
implementation ignores the context, the parent exits as a terminal error after the deadline, and late
completion is not projected out of the buffered channel. Queued actions of discarded generations are not
sent remotely. The queue capacity is in the configurable `1..65536` range, and the current default value
for Phase 0 is 4096.

The code domain of normalized discrete input is owned by `PressedToken.Validate` as a single source of
truth. `InputAction.Validate` performs the same verification by converting key and button actions into
tokens, so the source queue, wire encoder, wire decoder, and destination runtime equally reject zero scan
code, unsupported keyboard bits, and mouse buttons outside of `1..5`.

`SourceHook` owns three fixed OS threads. The first owns the dedicated message loop for `WH_KEYBOARD_LL`
and `WH_MOUSE_LL`. The second owns the message-only Raw Input window and the `WM_INPUT` reads. The third
owns a hidden touchpad-capable wheel capture window. Start the edge orchestrator only when all three
surfaces are ready. Drain queued Raw Input packets in batches using a reusable 8-byte-aligned 64 KiB
buffer without blocking hook dispatch. The mouse hook callback updates the latest screen X as atomic
state, which the Raw Input and capture threads read. A short mutex serializes hook/Raw's stateful edge
observations. Message commands and bounded acknowledgments serialize activation and deactivation of active
capture. Active focus loss, registration removal failure, capture retaining the foreground after hiding,
and failure to detach the thread are source-hook component failures. If only the exact saved-focus
restoration fails and capture has demonstrably released the foreground, keep the hook running. The fixed
capture thread also serializes attach, retry, and detach in the foreground fallback. There is no retry
loop. A detach failure is terminal and ends the thread. Do not record HWNDs or thread IDs. The keyboard
callback, window wheel mapper, Raw Input mapper, `BoundaryIntentEmitter.Observe`, and
`SourceSession.Offer` do not perform network I/O. Dereferencing Win32 hook data and mapping hook events
have separate panic boundaries before remote enqueue. Convert a mapper or edge observer panic to a fixed
error without exposing its payload and retire the source generation. The edge intent handoff to the queue
of capacity 1 is non-blocking. Drop a new intent if one is already pending. Raw Input allows only one
registration for the mouse device class per process, so the product source, pointer shadow probe, and lab
capture share a process-wide hook gate.

`OutboundController` is a source-side lifecycle owner shared by the boundary orchestrator and control
dispatcher. In boundary intent, only `LeaseRequest` is sent and source suppression is not turned on. For
destination, prepare cursor and return detector and use `LeaseGrant` in `INBOUND_PENDING`. The source
applies the grant of exact session·lease·epoch and then activates `SourceSession` and touchpad capture.
When preparation is successful, `LeaseCommit` is written first in the ordered connection, and
`INBOUND_ACTIVE` and cursor entry in the destination are confirmed only after the commit. If preparation
fails, both prepared states are rolled back to `LeaseAbort`. commit/abort In outcome unknown, reject,
revoke, and session failure, suppression is first turned off, pending cursor is rolled back, and then
converged to runtime cleanup.

`BoundaryOrchestrator` sequentially consumes the capacity 1 intent queue and creates a `crypto/rand`-based
128-bit session ID and a separate 128-bit epoch for each new outbound request. Intents that arrive while
the runtime is not `LOCAL` or source suppression is already enabled are discarded without touching the
current session. Failure to create entropy and failure to write the initial request is delivered to the
supervisor as an orchestrator error.

`LeaseRequest` includes the `LEFT` or `RIGHT` edge beyond the source. Destination `CursorEntryPort` places
the approved `RIGHT` request inside 1px on the left side of the virtual desktop, and the `LEFT` request
inside 1px on the right side in the vertical center. Only after cursor placement is successful, activate
the inbound runtime and write a grant. Authorization reject does not move the cursor. For coordinate
mismatches that have secured batch snapshots and readbacks, the request is rejected as `LeaseReject` and
the connection is maintained only when the conditional rollback is normally completed before the grant.
Unknown results, rollback failure/unclassification, cancellation, or reject transmission failure are still
treated as session failures. Does not replay input or retry cursor placement. Detailed contracts are
recorded in [Entry mismatch rejected](../experiments/cursor-entry-mismatch-rejection.md).

The destination input adapter arms the return detector with the current inbound session·epoch, but does
not consider it return-ready immediately after entry. Entry into source `RIGHT` is from the left to right
of the destination, and entry into source `LEFT` is from the right to left of the destination. You must
move more than the configured rearm distance and then return to the entry edge to issue a non-blocking
return intent only once. Old queued intents are discarded from the new session arm, and the runtime only
grants local revoke when the current inbound session·epoch exactly matches and there is no pressed input.
The approved revoke first cleans up the destination with `LOCAL` and then uses `LeaseRevoke` of the exact
session·lease·epoch, and the source releases suppression after receiving it. Contention between intent and
button-down is handled as a detector rearm rather than a session failure.

A successful local return leaves the exact session·epoch and next sequence of the discarded inbound stream
as a tombstone. Continuous input that has already entered the source writer before the revoke is
transmitted in the opposite direction is not injected from `LOCAL` and only the tombstone sequence is
advanced. A new inbound grant discards the tombstone, and other session/epochs, duplicates, and sequence
gaps continue to be protocol failures.

EOF, cancellation, malformed frame and dispatcher failure of source `RunSession` must pass through `Fail`
of outbound lifecycle. This path first disables source suppression and then performs bounded runtime
cleanup. Only the runtime is changed to `LOCAL`, and an exit path that leaves hook suppression is not
allowed.

The runtime maintains the owner lock until the port call ends. Therefore, the effect and input port should
not re-enter the same runtime API, and only clearly limited calls inside the adapter should be provided
instead of performing the slow I/O directly. Transport and Windows adapters only deliver events and input
through this runtime boundary.

Durable state commit, optimistic version compare-and-swap, transition history and command idempotency are
still follow-up boundaries. The destination discrete input of Phase 0 `agent-session` is injected into a
separate crash guard after receiving the down intention ACK, and the guard state is removed after a
successful up. In parent pipe EOF, protocol error and normal disarm, the guard releases the remaining
tokens in reverse order. IPC ACK and process termination must each be completed within 2 seconds, and
timeout is a session fault. Guard terminates after recording the termination reason and aggregate release
count in a separate no-replace JSON. The normal agent report only references the basename of this file,
and the checker compares device/build and `DISARM` zero-recovery in the same directory. Parent crash
evidence requires `PARENT_EOF` and the actual release count. The subprocess test proves that this
independent cleanup owner is executed after the parent is forced to terminate, but it does not prove the
actual actual `SendInput`, physical input concurrency, simultaneous termination of guard and agent, or
power off.

## Peer transport

MVP transport framing follows `docs/adr/0003-ordered-peer-transport.md`. Bounded frames are read in order
from one ordered stream, and transport only verifies control, input, heartbeat kind, and payload size.
Payload decode and runtime calls are the responsibility of the adapter that owns the authenticated
connection.

The server and client TLS config allows only TLS 1.3 and uses `krasis/1` ALPN. The server requests a
client certificate verified by the trust root, and the client also verifies the server certificate with an
explicit expected server name and trust root. After authentication is completed, the leaf certificate's
SHA-256 fingerprint and EKU-based role are created as `AuthenticatedPeerContext`, and the required
transmission is made from `PeerConnection` to the agent session and `LeaseAuthorizer`. Fingerprint is a
stable identity that does not copy the certificate subject or original certificate to the log. System root
fallback, insecure skip verify, and anonymous connections are not used.

`PeerConnection` exposes the bounded frame reader/writer only after mutual TLS and ALPN verification are
completed. Writer calls are serialized within the connection to prevent frame bytes from multiple
producers from being mixed. If payload decode fails, the input dispatcher fault cleans up the active
`SessionRuntime`, and rejects non-input frames incorrectly delivered by the router without touching the
runtime state.

## Resident agent session assembly

`internal/agent.RunSession` ties the next lifecycle to one authenticated peer connection.

- Start the `SourceSession` worker first, and start the low-level source hook and boundary orchestrator
  only after it is ready.
- The outbound controller, inbound lease responder, and return controller share the same `SessionRuntime`
  connection.
- When a peer crosses a boundary, source suppression is activated only after an exact lease grant.
- When the opposite peer crosses the boundary, the same process operates as a destination input adapter
  and return controller.
- If one of the source worker, hook, boundary orchestrator, return controller, or peer reader terminates
  abnormally, the common context is canceled and all others are recovered.
- `context.Canceled` or `context.DeadlineExceeded` returned by the worker is also treated as a normal
  teardown result only if the common session context has already been canceled. If the session context is
  alive and the component cancels itself or ends due to a deadline, it is promoted to component failure
  and the remaining workers are recalled.
- If the termination result is not `LOCAL`, it is not reported as a normal termination.

`internal/agent.RunSupervisor` repeatedly executes listen or dial connection source outside this session
assembly boundary. The supervisor status is `STOPPED`, `ACQUIRING`, `ACTIVE`, and `BACKOFF`, and
transitions that are not in the transition table are rejected. Failure to acquire a connection and failure
of an active session are observed as different types of failure, but addresses, certificates, session IDs,
and raw error strings are not included in the snapshot. After the supervisor starts, if any terminal
return is encountered, the connection source is closed and the last observer snapshot is converged to
`STOPPED`. If the connection source returns a partial connection with an acquisition error, that
connection is also closed before retry, leaving no ownerless transport. The same connection close error
that the session owner has already observed and included in the session error does not prevent retry after
`LOCAL` cleanup. Close errors and partial acquire Close failures that are independent of session errors
are terminal. The first failure of the session component is projected to the observer with only the stable
component name, and the lab observer also fixes the first non-empty component so that it is not
overwritten by subsequent retry failures. The internal error cause is preserved in cleanup and `errors.Is`
judgment, but the original text is not copied in the report. The source wheel leaves physical hook, raw
and active capture window observation, mapping, queue accepted/rejected reason and successful send to the
aggregate pipeline. v13 aggregates `rawObserved`, `activeHookMoves`, `activeHookButtons`,
`windowObserved`, capture activation/deactivation and focus restore categories. If there is a source
action, capture activation is required, and the clean report must match the sum of activation/deactivation
and focus results. If there is a restore failure, it is classified as a post-hide release outcome, and
there must be no hidden capture retention or thread detach failure. These counters do not correlate to the
same OS event, so they do not imply exact equality or raw payload ownership. It is `rawObserved>0` or
`windowObserved>0`, but if it is `sent==0`, it fails with the corresponding stable unforwarded code. If
the already started send of the discarded generation fails late, the current generation is discarded
without being terminated, and only the current generation send failure is a source session failure. The
active connection shares the close-once owner assigned by the supervisor with the session. Even if two
boundaries attempt to close simultaneously, the actual transport close is executed only once and the
result of the first close is preserved. If raw socket close fails after connection, listener, or TLS
authentication failure, the existing termination cause and close error are returned to the caller, and it
is not retried as a connection whose closure is uncertain.

The retry interval doubles from the first 250ms and is limited to 30 seconds. If the session fails after
being maintained for more than 30 seconds, the next attempt reverts to the first interval. This value is
currently the default for single peer experiments and is not the product SLO before physical device
measurement. Jitter is not yet applied in the MVP topology, which has only one listener and one connector.

The supervisor obtains a new connection only when the session termination result is `LOCAL`. If cleanup is
not completed and remains in `FAULT` or other state, it is not covered by reconnect and the supervisor
itself fails. All terminal terminations, including context cancellation, unexpected clean session return,
and unsafe final state, close the listener and active connection and converge to `STOPPED`.

The emergency observer in front of the source hook detects physical `Ctrl+Alt+Shift+F12`. Since the
modifier event may have already been delivered during the active session, first turn off suppression in
the chord terminator and start session fault cleanup to induce `ReleaseAll` of the destination. The F12
event itself is not put into the remote queue but is passed to the local hook chain. The supervisor
classifies `ErrEmergencyRelease` as a terminal operator event and does not reconnect. This chord is a
Phase 0 lab contract, and the product setup policy has not yet been decided.

`ListenSource` and `DialSource` place TCP and TLS details outside the supervisor core. The listener
separates the accept loop and pre-auth TLS handshakes and performs up to 4 handshakes simultaneously. If
each handshake is not completed within 5 seconds, the socket is closed. While all slots are full, new TCP
connections are immediately closed, and connections that come in while the supervisor is not waiting for a
connection are also closed and not transferred to the next session. When creating `PeerConnection`, both
must pass TLS 1.3 mTLS and ALPN authentication to hand over the connection to the application. Credential
storage and rate limits per IP are owned by the transport boundary. Product `krasis-agent.exe` has a
session-local single instance and authenticated loopback API, and `krasis.exe` only projects that API. The
product network session adapter and tray remain in #15 and subsequent activation operations. Therefore,
the Phase 0 listener is only opened on a trusted private LAN or personal hotspot, and will not run on a
public LAN unless the Windows firewall allows the connector address. The launcher does not automatically
create firewall rules.

The control payload version 3 allows only wire-only commands `LeaseRequest`, `LeaseGrant`, `LeaseReject`,
`LeaseCommit`, `LeaseAbort`, and `LeaseRevoke`. All commands include session and epoch, and grant, commit,
abort, and revoke include lease. Internal state machine events such as `FAULT_DETECTED` and
`RELEASE_ALL_SUCCEEDED` are not wire commands and cannot be serialized or injected by peers.

An authenticated peer session read loop sequentially dispatches control, input, and heartbeat frames in an
ordered stream. Payload errors, incorrect direction, handler failure, EOF, and context cancellation all
close the connection and call the runtime's fault cleanup. EOF is not treated as a normal end of control,
and even if the connection is terminated without an explicit revoke, it must converge to `LOCAL` after
`ReleaseAll`. The peer session closes the connection with a close-once owner shared by cancellation
callback, dispatch failure, and function termination. In reality, Close executes only once, preserves the
first error, and returns the cause of EOF·context cancellation·runtime cleanup and the connection Close
error to the caller. Even if the agent supervisor requests Close again, sessions that use the same owner
result and include a closure failure are not reconnected.

The semantic order of runtime transition and frame is not guaranteed only by the frame writer's byte
mutex. ADR 0005's `SessionWriteCoordinator` owns the state reconfirmation, reservation, and write order of
grant, reject, revoke, input, and heartbeat. A read or dispatch failure first closes the connection to
wake up blocked writes and then performs bounded cleanup in the same coordinator, and source suppression
disables both before waiting for and after acquiring the lock. heartbeat decode, liveness domain and
coordinated send primitives were implemented. When the caller injects an explicit interval and longer
timeout policy, the optional worker acquires the same coordinator and reads fresh local monotonic
observations to check deadlines and perform heartbeat writes. The ticker time before waiting for the
coordinator is not reused on the basis of deadline. Deadline fault cleanup uses a bounded context that
separates session cancellations to prevent held input releases from being truncated by concurrent
cancellations. If bounded cleanup times out before acquiring the coordinator, the runtime state is not
changed by guessing from outside the coordinator. The original session fault and cleanup deadline are
included in the error, and the supervisor stops reconnecting because of the non-`LOCAL` snapshot. The
cleanup operation has been executed, but if `FAULT` remains and the context is alive, the existing fault
recovery transition of the state machine is executed once more within the same coordinator. Since the
successful release token has already been removed from `PressedState`, only the remaining tokens are
retried. If the second attempt also fails, `FAULT` and the remaining tokens are preserved, the supervisor
terminates, and infinite retries are not created. After a successful heartbeat write and runtime
observation, an optional observer records aggregate evidence. The observer is called outside the
coordinator, does not project the session ID to the report, and restarts the receive gap baseline in the
new session. If there is no policy, there are no workers, and the product default and `agent-session`
evidence contract are still `UNDECIDED`. Inbound input and heartbeat dispatch change the runtime within
the coordinator, and malformed control is cleaned up after connection close, so semantic frames are not
successfully recorded after a fault transition.

Wire transmission is performed by the peer session orchestrator, not the state machine effect executor,
after a successful runtime transition. `BeginOutboundSession` first confirms `PENDING` and then writes
`LeaseRequest`, and if write fails, the pending session is discarded. `LeaseResponder` of the destination
passes `AuthenticatedPeerContext` and request metadata verified by transport together to the authorization
policy, and depending on the policy result, sends a reject or activates the inbound runtime and sends a
grant. Phase 0 `agent-session` strictly verifies the `krasis.trust-store/v1` document at startup and
rereads the protected store at each inbound lease authorization to check the fingerprint, role,
`AllowInboundControl` and revocation status. A reload error does not return to the existing allowlist but
is fail-closed. Already active leases are not terminated asynchronously by the file watcher, and
termination is applied from the next inbound lease. `peer.pem` is used only as an identity source in
`trust import`. If the grant write is uncertain, the destination is also cleaned up immediately. Input
writing is performed after the runtime reserves the sequence, and if the write result is uncertain, the
entire session is discarded without reusing the sequence.

Ordinary input admission takes one fresh console observation while the login-owner gate is held. `Owner.Retire` reports whether an existing pre-login owner required cleanup under its own lock. Only actual retirement requires the second console observation; its failure, a changed console, a fenced/closed owner or cancellation still rejects admission. Every later lease/input authorization remains independent; no observation is cached between requests.

A crashguard child owns one bounded 128-byte ACK reader for its complete process lifetime. Both the guard ledger client and native input exchanges consume that same reader under Process.callMu; input exchanges never read raw stdout or create a per-exchange buffer. Process stdout remains the underlying close/abort owner. Buffering changes no ACK validation, command sequencing, cancellation budget or native-retirement proof.

For preparation on a serial endpoint, approved entry bounds its preparation-completion wait with an independent timer for min(remaining hint lifetime, 300ms). The completion signal follows native cleanup. Timer or context expiry requests cancellation, and entry still acquires the input mutex after that cleanup. On the installed preparation-only endpoint, the resident agent registers one demand under the input mutex and performs the request outside it. Entry proceeds while the receipt is pending. The service still joins candidate construction and retirement before transferring ownership. Agent shutdown cancels and joins the registered demand before releasing installation pins.

Fresh preparation hints retain a usable unbound candidate until its actual fixed 3s expiry, including its final 750ms. They do not destroy it merely to restore an entry reserve. Expired candidates still require joined native retirement before replacement; no timer renewal or periodic idle construction is added.

Each crashguard process reuses one serialized IPC execution goroutine and response channel for live commands. The protocol gate, original command deadline, per-command authorization and failure fencing remain unchanged. Retirement joins in-flight work and the reusable owner. The single shutdown/disarm exchange retains its independent bounded execution so that an exited process cannot discard retained protocol failure evidence.

Peer frame encoding performs a final admission check immediately before its first TLS write. Expiry during deadline setup or encoding is reported as zero-byte admission failure, after joining deadline cancellation and clearing the deadline. An attempted TLS write that fails still closes the socket; no ambiguous frame is retried or ignored.

g493 isolates one slow idle source admission inspection from peer-session teardown. Its original one-second query budget still rejects that boundary intent. Only a fully written sourceAdmit with no active capture and no prepared cursor may retain one pending reply for up to two additional seconds, capped by the previous standby idle bound. No capture/cursor/heartbeat command may pass it; late decisions are discarded rather than reused. A later boundary intent requires a fresh sequence and fresh authority.
Exact ACK operation/sequence and decision validation remain mandatory. EOF, malformed replies, revoked authority, an unresolved drain deadline, active suppression and prepared cursor state retain fail-closed behavior. Stop drains the exact pending query and still requires its independent native retirement proof. Drain completion does not renew a liveness timestamp or certify retirement.

g494 uses the prepared-input console launch mode for cold installed ordinary leases too, including replacement after a candidate's fixed 3s expiry. The unbound native input/release pair starts alongside the console bootstrap rather than after lease validation. No input capability, agent pipe, image pin or binding reaches those children before the existing authenticated bootstrap. Capture, presentation and direct/portable launches keep their previous modes. Retirement must still join before replacement; the one active plus one unbound candidate and three-process job bounds are unchanged.

After full NewClient admission and the startup-cancellation join, only an installed ordinary input client marks delivery as isolated. Its per-command agent-side check validates the pinned service/pipe-owner presence; the native child independently performs a fresh full service check followed by the authenticated desktop's fresh agent/session check and parent/lease checks immediately before injection. This removes one duplicate agent-side SCM/WTS lookup per input, not the native authorization. No readiness report, wire flag or cached success can select this policy. Generic/direct clients, capture, presentation, initial admission and recovery retain their full-check policies. Presence failure, native rejection, invalid/missing ACK and failed retirement remain terminal; commands are never replayed.

g495 shares the genuine installed SYSTEM service's unbound launch path between speculative preparation and cold ordinary input. Cold demand retains full agent admission, but the six process-creation checkpoints validate the protected service owner rather than issuing six additional WTS agent queries for a child with no input handles or lease. Direct/capture/presentation launches retain their agent policy. The cold child has no speculative-expiry timer; warm candidates retain their fixed 3s timer. Full fresh agent/session checks still precede authenticated bootstrap and handle transfer. Neither a portable process nor a missing protected installation can select this launch.

The existing ServiceBootstrapValidation span starts before candidate retirement and cold construction. It includes that work and must not be described as pure authentication or SCM/WTS time. Its nested ServiceLaunch/ServiceChildConnect spans must not be added to it.

Installed ordinary native input also publishes fresh service-query and desktop-scope timing in the existing 24-byte ACK fields. The journal copies those nested stages only if exactly one matching successful native input exchange occurred during the current command. Its apply stage still measures the containing IPC completion, so these stages are not additive. Idle/composite/failed/unmatched exchanges and contended diagnostic snapshot gates leave native stages unobserved. No input value, new frame, probe, query, authority cache or retry is added; native service, agent, parent, desktop and lease checks retain their order and failure behavior. This lets the same worst input ACK distinguish a slow service query from desktop/agent preparation even when detailed SendInput sampling did not select that input.

g500 overlaps each native command's fresh service query with its independent
agent/desktop check. Input waits for both. If the service query is unfinished at
the desktop callback, that callback performs no input; after joining the query,
the worker reenters the scope for fresh agent/desktop validation. Parent, lease
and cancellation checks run again there. A desktop failure still joins the exact
service query before proof handles can close. The serial dispatcher owns at most
one such query; no proof is reused across commands and input is never replayed.
Service and scope measurements now overlap; the journal apply field remains the
containing IPC span and must not be added to those nested native measurements.

Unbound console preparation pins the verified installed SYSTEM service's exact
process and protected image for one launch transaction. Its six creation gates
check that live process and the still-open matching installation instead of
repeating full self-identity inspection at every gate. The initial full service
inspection, actual suspended-child inspection, active-console checks, exact job
ownership, final agent/lease bootstrap and independent native authentication
remain mandatory. Capture/presentation launch policy and the fixed 3s candidate
expiry are unchanged; a failed pin close rejects and retires the owned candidate.

Source capture writers obtain full proof and pinned-owner presence before immediate wire-gate admission. Input/return presence shares the restricted full-proof query owner, leaving the mandatory heartbeat presence lane and its reserved global slot independent. Completed replies obtain fresh presence before TryLock too. Any gate contention discards those proofs and rechecks them; no native authorization query runs while holding the writer gate. The existing single pipe, sequence order, one-second write budget, four global query slots and three restricted slots remain unchanged.

Capture cleanup bounds waiting with its existing timer and drains queued exact native-owner completions when that timer fires. Observing all owner completions proves join even if their timestamps exceed the nominal deadline after scheduling delay. Missing completions still deny join; returned hook/window/desktop cleanup failures remain terminal. No timeout alone proves retirement and no expired capture generation is renewed.

Only source InputPointerMove delivery may use the bounded optional full-proof/presence query owner before immediate wire-gate admission. Expiry of a submitted read-only query discards that unsent delta without consuming sequence, bytes or liveness. Native handles and the shared four-slot/three-restricted-slot limits remain owned until the query returns. The next sample requires fresh full authority and presence; no late result dispatches input. Repeated waiting on the same stuck query, capacity/admission expiry, caller/owner cancellation, native rejection, key/button/wheel transitions and attempted/partial writes retain failure behavior. This changes no command ACK, lease deadline, native retirement requirement or outcome-unknown replay policy.

Input Client.Close first fences the channel and interrupts pending wire work, then joins the in-flight input gate. It rechecks that same channel's pipe/proof resource retirement after the join instead of retaining the earlier pending-query verdict. A native query still pending at that point, or any actual resource-close failure, remains an error. This check proves only channel cleanup; independent native release/job retirement receipts and terminal input outcomes remain mandatory, with no additional wait budget, replay or authority renewal.

g509 bounds unsolicited source-boundary delivery to one unacknowledged batch
(at most 16 ordered samples / 1KiB) on the existing 4KiB local source pipe.
Its last packet carries its own exact sequence as a receipt request. The agent
reader enqueues that receipt without waiting for command serialization; the
capture control loop sends a presence-authorized boundary-ACK command and joins
its exact reply before shutdown. The worker's ordered command reader handles
this receipt without native desktop dispatch. Foreign, zero and duplicate
receipts fail validation and never renew input authority. The next boundary
batch waits outside the wire gate, proof queries and one-second write budget;
fresh full authorization is still required after receiving credit. This bounds
advisory pipe occupancy while leaving command replies/retirement room to proceed.
Native attempted/partial writes remain fatal, unsent observations are not
replayed, and the existing bounded observation queue may still drop on overflow.
This contains advisory backpressure; it does not prove the A runtime stopping
delay is fixed or prevent all active-input stalls during process-wide pauses.

### g537 active-input pipe backpressure

The protected source writer now also bounds unread actions to 16 frames (1KiB).
The medium-agent reader returns one presence-authorized, one-way consumption
receipt per eight action frames using the existing private sourceBoundaryAck
command. Action counting spans epochs and includes discarded old-epoch frames:
consumption returns capacity, never certifies delivery to the remote peer.
The existing one-boundary-batch window remains separate. Exact ending sequences
identify receipt owners; future, partial-group, foreign and duplicate references
remain protocol failures. No public protocol or peer capability changes.

After 16 actions, further input waits outside the wire gate and the one-second
proof/write budget, honoring caller and capture-owner cancellation. A fresh
authority check and current-generation check follow admission. Input ordering,
key/button transitions, attempted/partial-write failure policy and native join
requirements are unchanged. Pointer coalescing remains in the existing bounded
SourceSession queue. The shared 4KiB pipe retains room for heartbeat, command
outcome and retirement frames even while the agent stops reading input.
This bounds pipe pressure; it cannot prevent arbitrary process-wide CPU pauses.

### Bounded unbound reservation after g510

Prepared console reservations now retain their exact unbound owner for 15 seconds instead of 3 seconds. Runtime admission and startup-profile validation use the same `handoff.PreparedLifetime` ceiling; the instant at the ceiling is expired. Hints cannot renew that original timer. There is still at most one spare and one single delayed reentry construction opportunity, with exact retirement joined before replacement.

Service authentication and native construction retain their original five-second startup budget. After service authentication, the console reads only the first bootstrap byte under a separate idle budget of reservation lifetime plus five seconds of bounded cleanup allowance. The remainder of the packet and actual lease binding start a fresh five-second budget. Partial packets, expired idle reads (including timer-delivery races), cancellation and failed deadline setup cannot bind. Every existing fresh agent/service/session, image-pin, lease-expiry and desktop check still runs before input authority is transferred. Capture/presentation and non-prepared console startup keep their existing timing policy.

A successful native constructor can remain unbound after its construction context expires; an incomplete or late constructor still fails its original budget. This prevents increasing the reservation timer from silently creating dead five-second candidates. Maximum spare residency rises by twelve seconds; no periodic keepalive or process replacement loop is added. The previous 273-275ms expired-preparation cases motivate this change but are not a measurement of the new build.

### g533 first-connection input preparation

After an authenticated peer connection negotiates input preparation, the
receiver offers exactly one initial local preparation demand before waiting for
physical movement hints. This uses the same fresh inbound trust/role/permission
check, LOCAL-state gate, 750ms timeout and two-second cooldown as later hints.
It sends no new peer frame, grants no lease and transfers no input handles.
The receiver goroutine is independent of capture and liveness. No periodic idle
renewal is added; the single candidate retains its original 15-minute expiry and
the service's retirement fences. Unsupported connections do not start this work.

The g532 first-entry readiness outlier contains 149.213ms of remaining builder
join inside a 267.456ms ready wait. Connection-start demand moves optional
construction ahead of an ordinary first approach. It cannot guarantee immediate
readiness for an entry arriving during startup or after candidate expiry.

### Windows native-child reply pipe

The native input/guardian parent reads child stdout through a private overlapped
named pipe registered with Go's IOCP poller, rather than an anonymous synchronous
StdoutPipe. The read owner yields without parking a dedicated OS thread in a
synchronous ReadFile. The same single buffered reader still owns guard and input
ACK framing. The parent closes its duplicate child writer immediately after
Start (including failures); child exit then produces EOF. Exact-process abort,
client sequence/binding validation, uncertain-outcome fencing and joined handle
cleanup remain unchanged. The pipe uses the existing private user/SYSTEM ACL,
random name and remote-client rejection. Linux retains its existing StdoutPipe.

### Joined source retirement during an outbound lease

The protected capture lease remains bounded to at most one hour. Its verified
final retirement can occur during an outbound lease, not just while idle. After
the native owners and client handles have joined, the resident atomically pauses
capture, invalidates queued forwarding and requests the existing local-return
revoke. It waits at most SourceCleanupTimeout for that return owner to complete
before selecting a replacement. Grants remain fenced after revoke completion
until the replacement announces readiness. No TLS reconnect or lease extension
is needed for a clean retirement. Cleanup/protocol/emergency errors, held local
presses, missing revoke completion and cancellation still fail closed. Ordinary
desktop refresh continues to refuse replacement of a live native capture owner.

### g538 foreground transition waits

The capture owner waits for Windows input/system activation events instead of
sleeping through NULL-foreground transitions. Each of the existing five retries
retains an absolute 10ms wait budget; unrelated messages cannot extend it or
prematurely consume all retries. New input wakes the owner to service internal
activation with the existing PM_NOREMOVE pump. Previously seen queued messages
do not cause continuous wakeups, and queued input, commands and WM_QUIT remain
untouched. The main request exchange retains its native reply event and 10ms
cancellation cap using the same wait. Fresh authority/desktop checks, actual
foreground ownership and the outer two-second command timeout remain required.

### g533 foreground requester scheduling

The existing window-free source monitor now uses the same best-effort
ABOVE_NORMAL priority as the three native input owners. It is already bound to
one OS thread; no new thread, native work queue or per-crossing allocation is
introduced. The foreground requester must wake before a capture can acknowledge
activation, so leaving this one dependency at normal priority permits priority
inversion under competing CPU work. Existing explicitly lower/higher priorities
are preserved. A successful promotion is restored before releasing the thread;
failed restoration keeps it locked so the Go pool cannot inherit it.

This is a scheduling hint, never authorization or foreground ownership proof.
The fresh desktop/agent checks, two-second command deadline, native ownership
verification, bounded fallback and fail-closed cleanup remain unchanged. The
g532 123.413ms capture sample contains 98.908ms of worker activation and 35.305ms
of foreground request/exchange. It does not isolate monitor scheduling from
Windows execution; a paired physical trial is still required to quantify benefit.

### g535 verified shutdown and boundary contention

Terminal source cleanup and peer read recovery retain their stop cause separately
from local confirmation that their cleanup completed. Multiple component wrappers
for one socket failure must not by themselves make recovery unverified. Source
confirmation requires the sender and interrupt to join and the runtime Fail
result to contain only its supplied cause. Peer read confirmation also requires
pending-lease rollback to succeed; close errors appended by its owner invalidate
confirmation. Timeout, additional cleanup failures, unverified native hook exit,
non-LOCAL runtime and pressed-ledger failures retain the original fail-closed
behavior. Confirmation is local control flow, never wire data or input authority.

OutboundController rechecks source readiness and LOCAL state after acquiring the
shared coordinator. If inbound preparation won while the local request waited,
only that local intent returns ErrOutboundNotReady; the inbound grant and native
owners stay intact. The shared request writer preserves actual validation and
write errors. No protocol, lease ordering, retry or query-capacity change is made.

### g534 source command dependency scheduling

The protected command dispatcher's callback uses the actual desktop owner's
thread at the input owners' best-effort ABOVE_NORMAL priority. Raising only the
reader and foreground monitor leaves this synchronous dispatch dependency at
normal priority. The input desktop's original binding, fresh per-command
authorization and cleanup remain independently owned by its scope.

Mandatory source proof/presence queries and an activation's agent preflight use
the same bounded priority scope. Capacity is reserved before starting their
native owner: the existing four-query maximum and three-proof limit still
reserve a presence slot. Advisory/preparation work and high-rate input writes
retain their previous scheduling policy. Every check is fresh; no authority is
cached or skipped, and native completion still owns query/handle retirement
after cancellation. Explicit priority policy is preserved and changed priority
is restored before pool reuse; failed restoration retains the OS-thread lock.

The g533 86.205ms activation outlier contains 16.412ms agent authority admission,
19.050ms worker read validation and 21.404ms dispatch before 23.650ms activation.
These elapsed spans mix work and scheduling. Matching pipe delivery is only
0.097/0.062ms. Correcting these priority dependencies targets a structural source
of CPU contention but does not prove the cause of every elapsed microsecond.

Activation's `capture.authority` and `capture.ipc.readAuthority` split agent
preflight and the worker's matching read admission into query execution
(`nativeMicros`) and the remaining admission/start/publication/resumption
(`waitMicros`). Native query elapsed can itself include scheduling; it is not CPU
time. Queries publish private timestamps, and only a completed, joined caller
merges them. Timeout or late results cannot mutate the attempt or its successor.
The read-side profile covers both fresh service and agent presence queries;
execution still performs its independent full authorization on the desktop owner.
The optional private ACK flag `0x81` adds eight bytes to the existing 112-byte
activation reply, within the same single authenticated pipe write. Legacy 64-byte
and 112-byte replies remain readable. Invalid diagnostic values are discarded,
truncated frames fail closed, and no extra RPC, proof query or retry is added.

### g511 source capture timing detail

The g531+ capture path sends its first foreground request to the existing,
window-free source monitor on that monitor's bound OS thread. The command caller
continues to enforce its original two-second budget independently. The window
owner prepares the surface, services sent messages and internal activation while waiting
on a per-attempt native reply event, and freshly verifies foreground before
committing capture. It never dispatches posted input, commands or WM_QUIT inside
this wait. One event has two exact owners (capture and the accepted requester);
the final owner closes it even after cancellation or a late native return. No
extra process, persistent thread or peer/IPC exchange is introduced. Fresh monitor
desktop checks, absolute request expiry, owner terminal checks, guarded activation,
ACK-before-input, fallback attach/detach, rollback and focus restoration remain.
An uninterruptible Windows call cannot authorize late capture or justify reusing
unjoined native owners; existing retirement fencing still applies.

`foregroundRequestMicros` retains the complete owner request interval, including
requester scheduling, desktop validation, sent-message service and reply wait.
Moving a wait to another thread must not make it disappear from this measurement.
The existing subsequent verification interval and private packet layout remain
unchanged. Native interactive smoke can compare this interval with the original
owner-thread request; full crossing improvement requires a new paired sample.

g532 uses `PeekMessageW(PM_NOREMOVE)` without the previous sent-message-only
category filter: the cross-queue foreground nudge is an internal input event.
Returned posted messages, input, commands and WM_QUIT are never removed or
dispatched here. A successful requester reply still services pending activation
before final ownership verification, including when that reply beats the native
wait. Expired, cancelled or terminal replies cannot start this final service.
Actual rejection retains the existing verified fallback and detach behavior.

g543 extends the existing best-effort NORMAL-to-ABOVE_NORMAL process scheduling
scope to the installed, authenticated input parent and its separate native
input/release children. The input parent enters only after capture/presentation
branches returned and service/agent/lease validation succeeded. Native children
enter only after their independent service/agent/parent/lease checks. Prepared
unbound candidates, presentation, GUI, network agent and service are excluded.
Each child restores its prior NORMAL class once; explicit priorities and later
observed external changes remain untouched. Failed promotion/restoration grants
no authority and requests no repair. No extra per-input calls, deadline changes
or detached cleanup are introduced. Under CPU pressure this is a scheduling
mitigation, not proof that all native/API waits are runnable starvation; fixed
process-count capacity and postinstallation physical comparisons remain needed.

g542 adds fixed runtime/trace regions for the actual wire-reader goroutine,
its enqueue, semantic writer permit/operation and each decoded lease control
kind. The GC sampler separately marks metrics.Read and OS counter collection.
An opt-in flight trace can now separate blocked I/O, runnable-to-running delay,
GC stopping and local processing in these regions. No region contains peer,
session, clipboard, key/button, payload or credential values. Existing JSON
timing boundaries and error/authority/cleanup behavior are unchanged; trace
annotations do not activate recording. Disabled writer-region tests assert
zero allocations. Runtime trail microseconds use runtimeDiagnostics.started,
while event elapsedMicros uses Logger.started: these origins must not be
subtracted directly. GCTrail.TriggerObservedAt/TriggerMicros provide a local
wall/relative anchor; use a single trace clock for precise scheduling analysis.

The receiver also marks profiled protected-input ACK reads as
`krasis.input.service_ack_read` while tracing is active. A matching ACK whose
native service write submission to first positive agent read takes at least
50ms requests the existing optional latency snapshot at the end of that read.
This retains the scheduling evidence even when remote control continues past
the recorder's lookback window. The span includes kernel I/O and resumption on
the agent. Use the trace to distinguish its syscall and runnable intervals.
The snapshot shares the existing sample budget and contains no input data.

The destination agent registers the authenticated service pipe's read handle
with Go's IOCP poller. The agent parks the ACK reader while the service reply
is pending. Native writes on the same handle keep their event and submission
checks. Close interrupts and joins both sides before releasing the handle
used by the process proof.

g541 also gives only the authenticated capture child's process a best-effort
NORMAL to ABOVE_NORMAL priority-class scope. Previously a critical authority
query was marked scheduled before creating a goroutine; that goroutine had to
run at the normal process base before it could raise its individual thread
priority. A `source-service-query-deadline-scheduled` result therefore identifies
pre-callback scheduling expiry, not an SCM query duration. The new scope covers
these scheduler dependencies and capture owner wakeups without changing the
GUI, service, network agent, other child roles, authority checks or deadlines.
Existing non-normal policy and later observed external policy changes are
preserved; normal priority is restored once on return. API failures are merely
unavailable scheduling hints, never authority success or service-repair errors.
The scope adds two priority queries/two writes per capture child lifetime,
zero additional per-command calls, and requires paired measurements before
claiming a latency improvement. A same-value external policy write cannot be
distinguished from the scope's setting; Windows offers no priority-class CAS.

g540 consumes a requester reply that arrives during internal message service
before entering another native message wait. On successful completion it samples
`GetForegroundWindow` and skips another `PeekMessageW` only if this capture HWND
already owns foreground. `PM_NOREMOVE` can still execute sent callbacks, so that
redundant pump is not free. Pending activation still receives message service;
the activation caller independently checks foreground before commit and retains
fallback on a changed owner. Cancellation, expiry, errors, native reply joining
and the two-reference event lifetime remain unchanged. No timing packet, cached
authority or input ownership changes. This removes up to one native wait and
one redundant pump when completion arrives during pumping; it does not bound
Windows scheduling or establish that all prior 47ms foreground delay was there.

Four appended native timing buckets separate fallback after first-request API
rejection from accepted-but-unverified activation, and transition recovery from
thread attachment. Twenty-one three-bit buckets occupy 63 bits in the same
64-byte activation ACK; there is no extra packet. Existing native stage indices
are unchanged; agent IPC indices in diagnostic capture arrays move by four in
g532. Compare historical arrays with their original generation's stage map.
This remains same-installation IPC, guarded by matching agent/service generation.

The existing matching 64-byte activation response carries three optional bounded microsecond measurements: post-to-owner handling, direct foreground request, and subsequent foreground verification. The prior queue bucket also includes command admission and remains unchanged for comparison. Exact observations preserve measured zero, first observation, negative acknowledgements and sealed-attempt ownership. Non-activation packets cannot carry these details. Old all-zero activation replies remain unobserved; this is a same-installation IPC detail and agent/input-service generations must match before physical comparison.

The g510 160.287ms capture tail had a 156.487ms matching response wait, but only 10-100ms native buckets for queue and foreground work. These observations do not identify one blocking Windows call. g511 adds detail without bypassing live authority, ACK-before-input, foreground/wheel ownership or rollback. No claim of a measured A capture latency reduction is made by adding diagnostics.

If g511 readiness, retirement or protocol validation fails, stop the affected
shared session. Use the verified g510 artifacts to identify the source commit
and build it as a new [recovery setup](../ops/rollback.md#recovery-setup-at-generation-n1).
Use g512 if g511 is the highest observed or issued generation. Confirm native
retirement before installing through the normal flow.
