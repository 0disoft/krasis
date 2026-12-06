# ADR 0064: Authorized channels and independent recovery for privileged input workers

- Status: Accepted for worker, service bootstrap and SCM entry point; installation/update and product integration pending
- Decision date: 2026-09-30
- Related: ADR 0062, ADR 0063, ADR 0036

## Presence admission under authority-query pressure

The process-wide ceiling remains four outstanding native queries, including
expired queries that still own handles. Full input authorization and advisory
preflights now also require one of three restricted reservations. They acquire
that reservation before shared capacity, leaving one shared slot available to
fresh presence checks. Client heartbeat preflight, worker read-side presence and
reply presence can use that slot; they still check the authenticated owner.
Presence cannot authorize capture, inject input, extend trust or renew an idle
deadline without an actual matching reply.

Both reservation waits retain the caller's deadline and observe channel close
without holding queryMu. After waiting, admission rechecks channel closure,
fencing and the lane owner. Every started query obtains a new proof. Both
reservations remain owned until the native query and resource retirement return;
timeout alone never releases a slot or certifies cleanup.

A virtual-clock regression starts four blocked full-proof requests. Previously
all four entered native work and service/agent heartbeat admission expired at
20ms without running either presence check. Now three enter native work and
both fresh presence checks complete without advancing fake time. Additional
checks retain the full-proof timeout, close cancellation, reservation cleanup
and expired-native-owner fencing behavior. Full-proof concurrency falls from
four to three, so sustained input authorization pressure may wait longer.

This addresses a reproduced admission starvation mechanism consistent with the
g462 capacity failures; it does not prove their individual field cause or fix
the separately observed boundary-write/gate timeouts. Native presence itself,
its lane, OS scheduling and wire writes remain bounded waits that can still
fail. No wire format, authorization rule, generation or installed binary changes
are part of this local change.

## Advisory boundary traffic during active capture

The worker's boundary queue now emits pointer samples only while its source
session is inactive. During active capture, movement already travels through
the ordered sourceAction stream, and BidirectionalBoundary.Ready rejects a new
boundary lease while that source is active. Sending another boundary frame for
each move only consumed the shared authority budget and reply/action pipe.
Emergency-chord detection remains before the filter. Fresh local edge/rearm
samples resume in their original order when the source deactivates.

The serial boundary sender also discards validated, unsent batches while the
writer has an active epoch, including after a native proof yields across
activation. No sequence is assigned and no pipe write is attempted for a
discarded batch. Invalid batches still fail validation. Actual input, native
authorization, exact command replies and joined retirement are unchanged;
attempted/partial write failures remain fatal and are never replayed.

A virtual-clock regression routes 1,000 active moves: all 1,000 units of input
reach the sink while the 64-entry advisory queue remains empty. Before the
change that queue filled. Another regression activates capture during a blocked
advisory proof: previously the stale batch attempted a write and timed out;
now it consumes neither a sequence nor a write. Local edge/rearm and emergency
release are checked through the real source session. This removes redundant
active traffic, not all possible OS scheduling or inactive-pipe stalls; field
stability still requires a new installed-build test.

## Input worker

`internal/inputworker` owns the entry and release of the remote lease as long as it has already been
granted. The wire request is of fixed size 48 bytes and the operations it allows are press, release, move,
wheel, heartbeat, close and expand the cursor below I/O. It does not receive any PID, execution path,
desktop, command, token or privilege. For each request, the exact sequence number and cryptographically
random 128 bit channel binding are checked. Binding changes with each new lease and is not a substitute
for process authentication.

The worker performs input and recovery on a fixed OS thread on `inputdesktop`. Input is processed through
the existing `application.InjectPress`/`InjectRelease`, and presses with uncertain success are also kept
in the recovery plan. It only removes presses that have not been sent. The response contains only the
fixed coordinates required for result classification, acceptance count, and cursor lookup, and does not
return native errors, keystroke contents, SID, or user name.

Input connection EOF, cancellation, order/binding mismatch, protocol error, input failure, lease
expiration, and close terminate the worker. The worker releases the pressed keys and buttons with a
separate, uncancelled 2 seconds recovery context. The number of failed releases is left for the supervisor
to check. It does not retransmit the same input from a different backend or assume recovery success.

The no-response limit is 2 seconds, and heartbeat will never extend the expiration of an approved lease.
There is only one reader, and new requests do not pile up in the infinite queue. There is also a deadline
for response writing, so a client that does not read the response cannot block input recovery
indefinitely. When canceling, the stream is closed and the reader is terminated and then restored.

## Failure stage observation

v6/v7 in the failure response passes as a fixed value the step that actually failed among scope entry,
input application, cursor readback, and executor completion. Maintain the existing apply/submission suffix
and distinguish legacy buckets with header bit 30. It does not convert buckets to millisecond
measurements. Only the reserved bytes in the failure suffix are used as step values. The bytes of the
success response and the certainty/acceptance count of the failure do not change. If readback fails after
input movement, it is still outcome-unknown and will not be retransmitted. Previous failure responses are
also read, and if there is no step value, they are left unchecked.

If source replacement is rejected, it is also determined whether the current owner is delivering input,
the idle gate has rejected it, or there is no registered owner. We do not attribute idle gate rejection to
a specific key or button. This fixed code contains no input, cursor coordinates, or credentials.

If there is no final recovery report, the service reads exactly the child process handle it owns before
cleaning up the job and records `workerExit`. The status is RUNNING/EXITED/UNAVAILABLE and the exit
code/confirmation is independent of the original Win32 error. exit code 0 is also not evidence of
successful recovery, so ErrRecovery when there is no report remains the same. PID Re-query, additional
standby, service restart, and input retransmission are not performed. Input ACK timeout·EOF·closed
channel·sequence mismatch are also left as fixed codes, and other errors are left unclassified.

## Windows forwarding boundaries

The process authentication module implements the base of 2·3 below. The entire perimeter must be connected
before product activation.

1. The service exclusively creates fixed-name local-only pipes. Remote pipe clients reject it.
2. The client PID is obtained from Windows pipe metadata, not wire. It maintains the process handle and
   checks the current console session, console user, restrictions/AppContainer, and the correct
   authorization agent EXE digest. The agent must run from the fixed protected location
   `Krasis/Input/krasis-agent.exe` in Program Files. A portable agent cannot connect directly to a
   privileged endpoint because comparing only the name and hash in a user-writable path may result in
   differences between the loaded image and the replaced pathname. SID is only used for authorization
   comparisons and is not logged.
3. The agent also checks the service PID·SYSTEM token·installed EXE digest. Do not trust service authority
   based solely on the pipe name or claims sent by the client. For inquiry, only SCM connect and service
   query permissions are requested and ALL_ACCESS, which requires administrator permission, is not used.
4. The channel is opened only after the existing mTLS·peer trust·lease·epoch·sequence has been approved by
   the verified agent. Workers use a new binding and pressed state for each new lease.
5. The service only executes its own EXE in the fixed installation location as a console worker. Changing
   the console, stopping the agent, updating, and stopping the service clean up the owning worker. The
   client cannot select the file or token source to execute.

This base is not yet connected to a resident agent, window guard, updater, or installation command. It
does not mean that SYSTEM service installation and A → B remote PIN input are successful. API·DB·The
distribution format and agent generation change together when integrating the product.

The zero value of `Authority` is always rejected. The authenticated agent's kernel process handle and
image read handle are maintained for the lifetime, and the process survival/current console session and
logon authentication ID are rechecked before requesting. Releases the handle only once upon exit. Even
after agent termination, key-up recovery of the same console logon is allowed, but when changing to a
different logon, release of the previous input is not injected. Even if the native error contains
owner/path information, it is replaced with a common error.

Privileged service installations and automatic updates must together update the image/acknowledgment
digest of this fixed protected location as a transaction. Endpoints that replace the service EXE with only
the digest or updater file path written by a general user are not permitted. Do not promote the current
portable agent or turn off the guard until the installation and deployment trust boundary is complete.

## Native Pipe Transport

`AcceptAgent` and `ConnectService` only use the fixed name `Krasis.Input.v1`. The server opens only at
SYSTEM·session 0 and sets first-instance·single-instance·remote-client rejection. The interactive user
only has stream·attribute access and does not include the FILE_CREATE_PIPE_INSTANCE bit, which creates an
additional server instance. Agent authentication is performed before reception, and service authentication
is performed before the client trusts the server response. `Channel`'s stream and authority are a pair
that cannot be changed externally. Service proof cannot be used as agent input authorization.

The overlapped I/O pins the buffer, cancels the exact request when timeout, cancellation, or close, and
waits for kernel completion. Before that, do not unpin the buffer or close the event/pipe handle.
Concurrent close closes the handle only once and waits for the same to complete. Pipe connections have a
maximum of 5 seconds and 2 seconds, respectively, and the sending and receiving deadline is also applied
to pending I/O. Service·agent mutual authentication and console worker execution are connected from the
source, and the actual installation SYSTEM path and remote input have not yet been verified.

## Based on console worker execution

`LaunchConsoleWorker` runs only on the service of SYSTEM·session 0·fixed installation location and the
authorized agent authority. It read-fixes its own EXE with the service's approval digest, and only
replicates the System32/winlogon.exe token of the current console session. Set UIAccess on the cloned
token, recheck whether the created child is actually SYSTEM·UIAccess·session·restricted, and run it.
Reconfirm agent/logon/console approval before and after token preparation.

The required privilege applies only to the duplicate impersonation token of the dedicated OS thread. The
tokens of threads other than the service process are not changed, and if impersonation release fails, the
thread is not returned to the runtime pool. Raw error·SID·username is not returned. The environment is an
empty Unicode block, the desktop is winsta0/default, the argument is fixed worker mode, and the client
cannot choose the path·PID·token source·session·command.

The child belongs to Job kill-on-close from the moment of creation and has an active process limit of 1.
There is no service crash gap from creation to job assignment. After authentication cancellation, session
change, and agent termination, the owned job is closed with an opportunity for bounded recovery. service
stop/update The supervisor must first close the input channel, wait for the release result, and then
terminate the worker. Forced process termination itself is not evidence of success in releasing the
pressed key or button.

The service entry point·worker bootstrap is connected to the initialization path below.
Installation/Product adapter has not been connected yet. The service or worker is not actually installed
or executed, and agent generation is maintained. General permission launch denial, native job limit, and
concurrent close are checked without input, and SYSTEM child execution and remote PIN input require
separate device verification.

## Agent input client

`Client` implements the existing `application.InputPort` by only receiving certified service proof. Agent
proof cannot be used as service proof. The lease/binding/absolute expiration agreed upon in service
bootstrap is used, and input/heartbeats are sent and received one by one. The response's order, action,
result classification, reserved bytes, and number of acceptances are checked, and native errors are not
returned. The same channel is not reused after lease expiration, service termination, incorrect response,
or transmission failure. If the response is lost after sending the input, it returns to `OUTCOME_UNKNOWN`
and does not retransmit the same input or move it to the general backend.

Canceling the call aborts pending read/write. Distinguish between successful channel closing and
successful worker release recovery. The release result must be received separately from the service
supervisor. Currently, the client has not connected to the product agent and will not replace the window
guard until the bootstrap/installation trust boundary is complete. Inspect the actual client/worker round
trip of fake input and EOF recovery/cancellation/lost response/invalid response/non-delivery/partial
transmission result classification.

## Service/worker initialization and release receipt

`ConnectLease` delivers the already approved remote lease to the authenticated service and waits for a
ready response from the desktop worker. The lease frame is a fixed 432 byte and contains only three
identifiers, binding, and absolute expiration. Rejects empty values, irregular padding, reserved bytes,
expiration, and expirations exceeding 1 hours. frame does not replace new authentication or mTLS
authorization.

The service creates a SYSTEM-only private pipe while the child is suspended, and only the handle of the
already authenticated agent pipe is replicated to the child. The client does not provide a handle or PID.
The worker re-examines the actual service PID·image digest and authenticates the agent again with the
kernel client PID of the replication pipe. According to the Win32
[DuplicateHandle](https://learn.microsoft.com/en-us/windows/win32/api/handleapi/nf-handleapi-duplicatehandle)
contract, ownership of the clone handle lies with the child, and the parent maintains the permission/image
pin separately. Explicitly enable SeTcbPrivilege of the replication token so that the worker rechecks the
console logon. The service process token does not change.

The worker announces ready only after preparing the actual desktop scope. The exit control has only one
cleanup request and does not receive any command, path, or token changes. After independent input release
is completed, the worker returns only the number of acceptance actions and release
attempted/released/remaining. The supervisor waits for this receipt and organizes the job.
Missing/incorrect receipts and remaining entries result in recovery unknown or failure and the next lease
will not be approved. The process exit itself does not count as a successful unwinding. This
initialization path is connected to the SCM entry point, and installation/update and resident agent input
adapter activation have not yet been connected.

## SCM execution and protected installation history

`cmd/krasis-input` only allows two fixed modes: `--service` and `--input-worker`. The service runs only on
the SCM, and the worker runs only on the SYSTEM/UIAccess token of the actual console. There is no
execution mode in which the client selects different PID·file·session·command.

`LoadInstallation` fixes reading of `%ProgramFiles%/Krasis/Input/INPUT-INSTALL.json`
`krasis.input.install/v1` records and fixes agent/service EXE. In JSON, only
schemaVersion·agentSHA256·serviceSHA256 is allowed. Deny the Krasis/Input directory, record, and reparse
point in the two EXEs, and check that the owner is SYSTEM/Builtin Administrators and that no other entity
has write, delete, or change DACL permissions. General user-owned directories, portable agents with just
file names, user-writable digests, and request paths are not grounds for approval. The installation code
must configure this owner·DACL·accurate two image digests into one transaction.

SCM stop/shutdown stops accepting new authorizations and waits for the release result of the current
worker. In the meantime, we will maintain StopPending/checkpoint. Failure to organize remaining inputs,
missing receipts, and jobs is returned as service failure and is not hidden through normal termination or
the next lease. We haven't run any service·worker installs or permission changes, and the new binary only
performs build checks.

## Recovery order of installation transaction

`install_transaction.go` implements internal state transitions of install, update, and uninstall.
Implemented Windows fixed location file staging·journal·restoration and SCM control backend. There are no
connections yet to the product updater and distribution installer, and there are no install commands that
can be called externally. Target digests should only be configured in future independently approved
installation payloads. checksum/BUILD.json or agent requests from remote bundles are not grounds for
execution approval.

Only one installer at a time owns a fixed installation location. Record the two existing verified EXEs and
their execution status, prepare candidate and rollback copies first, and then check the worker's clean
release. After that, replace the fixed file·SCM configuration, check startup·trust·readiness and commit.
The zero target is uninstallation of the existing installation and uses the same rollback.

Save the steps in your durable journal before each effect. The journal only includes the steps, two image
digests, installation/execution status, and does not include the path, command, PID, or input content.
Regular format, required fields, and size are checked, and duplicate/unknown field and impossible states
are rejected. The journal only describes the recovery location and does not grant installation
permissions. The Windows backend must separately verify the record's protected owner/DACL, fixed paths,
and pinned images.

Interruption before commit is recovered only in the rollback direction. In case of failure to prepare a
replacement or new service, a separate 20 second context clean stops the candidate and restores the
previous two image·SCM configurations. It will only restart if the previous service was running, and a
first installation failure will revert it to its absence before installation. If the key/button release
receipt cannot be verified, the journal is maintained without restoration, starting another backend, or
deleting artifacts. User cancellation does not cancel the recovery context. If the journal write result is
uncertain, stop further effects and check the actual durable record in the next run.

Failure to clean up artifacts after a durable commit will not revert new installations that have already
been confirmed. The next run will revalidate the new installation and complete the cleanup. No new
transactions will be started before cleanup is complete. The backend's step-by-step effect should be
idempotent after the crash, and Finish should only remove transaction possessions and finally delete the
journal.

With a fake backend, it checks for first installation, update, and removal, crashes at each stage, errors
before and after journal saving, candidate preparation failure, input release failure, cancellation,
cleanup failure after commit, and lock conflict. This check does not indicate a successful replacement of
actual Program Files or service installation.

## Ownership and replacement of Windows installation files

`installFiles` selects the OS's Program Files location only from an already elevated installer. It does
not elevate the general agent or receive the environment variable·RPC path. If there is an existing Krasis
directory with an insecure ownership or DACL, it will be rejected rather than overwriting the ACL. The
created object is owned by Administrators, and write permission is granted only to SYSTEM·Administrators,
and only read/execute is granted to Users. It maintains root's read handle to prevent it from being moved
to a different location, and serializes execution between installers with a fixed lock file that does not
allow sharing.

The candidate·rollback·retired directories are fixed to `Input.stage`·`Input.rollback`·`Input.retired`,
respectively. Only digests and steps that are not used for execution approval are stored in the journal.
The pending file is written and flushed after checking the existing owner/DACL·reparse·hardlink, and is
replaced with MoveFileEx (REPLACE_EXISTING|WRITE_THROUGH) within the same root. This is a process outage
recovery procedure and does not certify the power failure tolerance of any storage device.

We've separated the internal constructor so that new files only receive independently approved embedded
payloads from trusted installers. In addition to the two SHA-256, PE amd64·Go command
identity·Windows/amd64·CGO off·clean Git revision·Check the same revision of the two images and duplicate
the bytes for storage. This verification is not a substitute for the publisher signature, and you have not
yet connected the embedded payload to your distribution installer. You cannot call it just because the
remote bundle checksum is correct.

Read and freeze the existing image, verify rollback copy, and prepare a candidate. Replacement is a
two-step process: moving active to retired and moving candidate to active, and any interruption in between
is rolled back according to the journal. If the existing agent grabs the file and the first rename fails,
the original is kept as is without deleting it. Cleanup targets only the three fixed files without
recursive deletion, and stops if there are unexpected files, subdirectories, links, or permissions and
maintains the journal. Windows File Check checks user-owned files for refusal to modify, content
preservation, cancellation, and zero store, and does not perform actual Program Files installation.

## Receipt for preparation/completion of service

Endpoint readiness or input release is not assumed based on the SCM's Running/Stopped status alone. The
service stores 80 byte regular records in `INPUT-SERVICE.record` of the fixed protection root. The
contents are only phase·kernel PID·random identifier for each run·installed service digest and do not
include input payload or user identifier. The installer that reads the records must also separately verify
the protected owner/DACL·fixed image·SCM and the actual process metadata.

The service writes the starting record first, creates a first-instance pipe, and atomically stores ready
before proceeding with agent authentication and lease reception. If ready recording fails, the channel is
closed and no input is received. Failure before ready can leave a clean record indicating that there was
no input. Worker recovery failure after ready is failed, and clean is used only when normal recovery is
completed. Clean save failures are also returned as SCM failure to prevent the installer from replacing
them just by terminating the process. Records are flushed/replaced in the context of 2 seconds,
independent of service cancellation.

Fake run without input blocks approval before ready, duplicate ready, recovery failure, post-cancellation
record, termination record save failure, and wire format is inspected. Actual SCM installation and remote
control verification have not been performed yet.

## Validation scope

`windowsInstallBackend` associates the transaction with a fixed Windows file operation and the SCM
control. It is created only by already elevated installers and protected roots, and the backend
constructor and payload are private. The execution endpoint is not exposed to the automatic update·CLI·UI.
Only connect/create is requested from the SCM manager, and the fixed
own-process·demand-start·LocalSystem·quoted EXE and --service argument·empty dependency/group·owner/DACL
are checked before control. Only query/read is allowed for Users. There should be no crash restart·custom
command·trigger, and no other existing services will be overwritten or deleted. If permission setting
fails immediately after creation, only those services that have not yet run are attempted to be removed
and the transaction record is preserved.

Start checks the session 0·SYSTEM·System integrity·unlimited token·fixed protection digest of the actual
PID and the ready record of the PID and digest. Stop holds the process handle and waits for a clean record
and actual termination. A clean record is required even for services that have already stopped, and only
the never-started state of SCM is treated as a separate case where there was no input. Removal
failure·missing/failed record·timeout does not proceed with replacement or restoration. The break between
the two renames is restored after collating the end with retired/rollback image. To remove, wait until the
SCM object is absent, delete the lifecycle record, and finally erase the journal. Protective roots and
lock anchors are maintained. It is currently a demand-start contract, and boot policy and product agent
execution transitions are subject to subsequent integration.

Reject config·ACL, check kernel string pointer range, zero backend, command role·byte ownership of clean
build payload without input. Since the actual Program Files placement/SCM registration/start/end and A→B
input were not executed, the physical device result of the native API combination is not yet verified.

Verify the classification of EOF·cancellation·absolute expiration·replay·wrong binding·uncertain
press·release failure·malformed frame·response result using in-memory stream and fake input. No actual
input is sent. Zero authority·different session·low integrity·restricted/AppContainer rejection, recovery
of the same logon after agent exit, and execution of close 1 times are also checked. In actual Windows,
its process token metadata and test EXE digest pin are checked without input. Pipe mutual authentication
and SYSTEM worker execution of the actual service and agent must be verified separately. In actual Windows
pipes, bytes·kernel PID metadata, reuse after timeout of pending read, simultaneous close during pending
read, and first-instance duplicate rejection are also inspected without input.

In 2026-10-01 intensive testing, inputworker/inputdesktop test, checkptr check, go vet and Windows EXE
build of `cmd/krasis-input` passed. The SCM state change was checked with a fake worker, and the actual
SYSTEM service, duplicating handles to other sessions, and remote mouse/keyboard/PIN control are not
included in this check. Until installation/update and product activation are completed, agent generation
is maintained as 104.

## Built-in payload installer

`cmd/krasis-install` will only accept `--install` or `--remove`. External file paths, manifest, checksum,
and arbitrary service names are not accepted. It is implemented in Go and does not add a separate C++
runtime. The general Go build refuses to be installed because there is no payload, and only the dedicated
builder embeds the agent·input EXE of clean committed revision and the two SHA-256 as `go:embed`. When
running, not only the hash but also the conditions PE·Go command role·revision·unmodified source are
verified.

The dedicated installation EXE contains the Krasis icon and `requireAdministrator` and `uiAccess=false`
manifests. It does not grant UIAccess to the installer itself and does not auto-elevate the product agent.
Only already elevated executions are connected to the existing fixed protection root and SCM transaction.
The application context is 60 seconds, and rollback uses the existing cancellation independent context.
Removal also goes through the same recovery path and leaves behind a protective root·lock anchor. It does
not change the certificate store or Windows security policies.

The result returns code·state as `krasis.input.install-result/v1` JSON. exit code 0 is installed/removed,
2 is invalid_arguments, 3 is installation_denied, 4 is previous_installation_restored, 5 is
recovery_required, and 6 is result output failure. Does not output native error string, path, user
identifier, or input content. The result code 6 does not mean that the installation was not performed, so
a status check is required before re-running.

g110 adds optional `diagnostic` and `diagnosticSaved` to the existing code state. Diagnosis includes fixed
stage·transaction phase·operation of the initial failure, numeric Win32 error and `win32Known`,
restoration result, and separate stage·operation·numeric error of restoration failure. Handle cleanup
failures are also separated into `closeOperation`·`closeWin32Error`, so the initial error or confirmed
restoration result is not overwritten. If the number cannot be verified, it will display
`win32Known:false`, error 0, which does not mean Win32 success. Error strings and file paths are not
saved.

The verified receipt is atomically stored as `installation-latest.json` in the receiving user's protected
diagnostics folder. Save failures are indicated by `diagnosticSaved:false` in the resulting JSON and do
not change the actual installation results or cause an automatic retry. This receipt is also included in
normal `diagnostics export` and peer diagnostic delivery. The receiving side re-verifies the fixed code,
field, and number, removes incorrect receipts, and displays them as `installationIncomplete:true`. Past
failures of g108·g109 do not retain the original numeric error, so B physical device receipt of the new
build is required to confirm the cause.

The first journal save on the g110 B physical device failed with `save/stage/file_move` and Win32 `32`.
Even in local Windows reproduction, with the writing handle closed, the `FILE_SHARE_READ` pin in the upper
folder prevented journal movement, and if `FILE_SHARE_WRITE` was also specified in the directory pin, new
save, replacement of existing journal, and child file organization were successful. g111 applies this
sharing mode only to directory handles. `FILE_SHARE_DELETE` is not allowed, preventing replacement of the
folder itself, and write/delete blocking of individual metadata·EXE handle and owner·DACL·reparse·single
link verification are maintained. This also applies to service receipt storage and installation cleanup
paths that use the same pin. Failure to close the verification handle that is closed before journal
replacement is also returned as a numeric diagnosis and no movement is performed.

`journal_unknown` means that additional installation, restoration, and cleanup were not performed because
the durable journal status could not be confirmed after a save error. An unconfirmed restore error number
does not indicate a successful restore, and the status is checked against the existing journal
verification/recovery path of the next attended installer. This failure will not be automatically retried
or the transaction file will not be manually deleted. The success of the native move reproduction and
restoration boundary test does not mean the success of the B product service installation or A → B PIN
entry.

g111 B execution is reported with exit code 2 and absence of stdout after service/file creation, and
stderr and final native stage are unconfirmed. The normal argument error path for code 2 also writes JSON,
so we do not confirm this observation as a argument error or a specific panic. Service 1077 is an
observation that has not started and does not prove installation completion or restoration success.

The g112 installer stores incomplete checkpoints in the same protected diagnostics location immediately
before running the native backend. `inProgress:true`, `result:5`, `recovery:required` and Fixed
`activeStage`·`activePhase` are the last tasks to be started and are not success/failure results. First
failure and restore failure remain in the existing fields. After a normal return, the final receipt
replaces the checkpoint, reducing the possibility that only the previous generation results remain at
intermediate terminations. Checkpoint saving is best-effort, installation/restore order is immutable, and
panic/error details are not recorded. It does not guarantee failed save or fatal termination, and the
final JSON·stderr·service·transaction status must be compared together.

After partial installation of g111, if you select an installation agent that matches only the file hash,
you can request a remote control lease from the stopped service and repeat A→B transition
failure/reconnection. g113 collates the fixed SCM settings·service security information·Running/PID with
the protected service-ready receipt phase/PID/image digest/run read-only before selecting the installation
agent in the UI. The same readiness checks apply to privileged backend selection for directly launched
installation agents. Do not start or modify unprepared services and select the existing, proven portable
agent path. General control recovery and administrator/PIN input are separate, and the actual privileged
lease authentication, authority, and recovery verification continues to be performed by the installed
agent. Contention that causes service termination after execution is left to existing input recovery and
connection failure handling, and automatic backend switching is not performed during control.

g114 ensures native structure alignment by making the SCM output buffer into `uint64` backing storage. The
byte array in the Go stack does not guarantee 8-byte alignment. In the local read-only EventLog query,
8-byte alignment was successful, and 4-byte misaligned address reproduced QueryServiceConfig internal
access violation `0xc0000005` and exit code 2. Default settings, failure actions, and trigger queries all
use the same bounded sort buffer. The order of service settings, permissions, and restoration does not
change. Distinguish between the local lookup success of this modification and the actual installation of B
and the success of entering PIN.

g115 identifies remote lease connection failures after a successful installation with a fixed
`installed_input_stage_*` code. pipe open, SCM/server PID·settings·state·process·image verification, lease
metadata/ write, worker-ready response and first failure during client verification are preserved. Known
native errors are classified only as 2/5/32/231/1314 and other/unknown, and the original text, user, path,
and input are not recorded. The existing authentication/retrieval/backend selection rules are immutable.
Successful installation does not guarantee actual lease-ready success, and this diagnosis alone does not
determine the cause of failure or assert success in controlling PIN.

`scripts/build-input-installer.mjs` creates output folders for each revision after confirming source clean
and does not overwrite existing output. Match the icon and the manager manifest against the actual PE
resource in the executable. Administrator resources are removed after building to avoid affecting the
regular test EXE. builder does not run installer. Currently, the installer is a local, unsigned artifact,
and automatic update delivery, actual service installation, and product input activation are subsequent
tasks. Even at this stage, the distribution generation remains 104.

## Backward compatibility with installer delivery

Starting from g105, the current UI·agent·CLI bundle can optionally include `krasis-install.exe`. If an
installer exists, checksum·PE·Go command role·same revision·clean source and `inputinstaller` build tag
are also verified. It is not allowed for existing legacy UI bundles or metadata below g104.
Pack→Read→Stage uses the same file list, and the execution target of UI continues to be `krasis.exe`.
Receiving installer is not approval to install, elevate, or run.

Currently, peer updates only support g105 and newer devices. Devices below g104 must be manually upgraded
to the latest setup. The latest Workspace and CLI use the current bundle from the execution location and
do not retrieve or transfer the g75/g90/g105 transition bundle. This limitation is for peer updates only
and does not apply to generation checks of local installations and the N+1 recovery procedure.

Builders of g106 or higher create installers of the current revision or only use output from the same
revision. Match the GUI linker flags so that the built-in agent is the same as the regular update agent
and match SHA-256. After including the installer in the checksum list, it checks the actual bundle
Pack·Read·Stage and the existing UI launch preparation. The installer will not run. Actual service
installation and remote PIN control requires product input path connection and physical device
verification.

### g116: ordinary-agent service proof without OpenProcess

The installation was successful on the g115 physical device, but the generic agent's `OpenProcess`
returned error 5 even though it had at least `PROCESS_QUERY_LIMITED_INFORMATION`. Service setup and pipe
lookup passed, only failing at `service_process_open`.

The service authentication of g116 maintains the fixed
own-process·LocalSystem·command·security/failure/trigger verification of the protected SCM object and the
digest/write lock/ACL verification of the fixed service image. The actual kernel pipe owner returned by
`GetNamedPipeServerProcessId` and the Running own-process PID of `QueryServiceStatusEx` must be the same.
The service handle is owned by the Authority and is closed when the channel ends, and the same kernel
PID/SCM status is rechecked after the image pin and before each use. stopped/pending/shared-process/PID
Change/view failure will be rejected immediately. Even if there is a delayed state of SCM or PID reuse,
failure of I/O in the existing pipe is fatal and no input retransmission or backend switching is
performed.

The general agent does not open service process/token and does not change ACL · Permissions · UAC
settings. Self-verification of the service SYSTEM/session and console logon·image authentication of the
agent are maintained. SCM+pipe owner is the basis for service authentication, and sole PID·pipe
name·receipt is not authority. Regression verification checks for cases where service permissions cannot
be created with only the actual native pipe and stop/restart · other PID · status · service type · inquiry
errors. A→B/PIN effects must be confirmed separately on the physical device.

### g117: privileged input latency stages

Remote PIN Esc/Cancel click and two-way input were successful on the g116 physical device, but stuttering
was reported. g117 separates costs from permission and desktop verification without reducing them. Wait
for mutex of ordinary client, check SCM/pipe authority, wait for request write, wait for response, check
console authority of worker, measure desktop scope incidental cost and actual apply. Worker scope is the
total executor time minus apply time and also includes scheduling cost, and response wait includes worker
cost, pipe delivery, and scheduling, so adding them together is not interpreted as total delay. Heartbeat
is also included in the same measurement window.

The response length is kept at 24 bytes, and only the worker's coarse duration bucket is inserted into
v2's existing reserved 3 bytes. The values only allow 0 (not measured), 1–5 (<1ms/<10ms/<100ms/<1s/≥1s),
and the fourth reserved byte is 0. The existing v1 continues to accept only cases where all reserved bytes
are 0, and rejects empty v2, out-of-range buckets, and incorrect sequence/op/status/certainty. Worker
timing is only counted after a valid matching acknowledgment. Service/agent image digest matching
verification is the same as before, so installation files of different versions are not mixed and
executed. The prohibition on retransmission of authentication/input order/expiry/release recovery/unknown
results does not change.

The log records up to 7 buckets per stage with a fixed `installed_input_timing_*` code for each 15 second
window, and flushes the remaining windows once when the lease ends/failures. Log sink panic does not
change input success/failure. Input type·Key·Coordinates·PIN·User·Path·Error The original text is not
added. g117 is a diagnostic enhancement and does not claim any latency improvement.

### g118: idle heartbeat yields to input

In the g117 diagnosis, maximum buckets 100ms–1s of client lock and response were observed, but the cause
of the overall perceived delay could not be determined as heartbeat and input were mixed. Reproducible
tests confirmed the redundant cost of waiting behind the input mutex where every 250ms maintenance is in
progress, and making a synchronous round trip again immediately after a success response.

g118 heartbeat does not wait on TryLock failure. The ongoing input owns bounded I/O and worker recovery.
When a lock is obtained, the existing failure·context·lease expiry and sequence upper limit are first
checked, and if there is a matching success acknowledgment in the recent 250ms, no additional request is
sent. Actual input success also updates the worker idle deadline, so no additional maintenance is required
during activity. A heartbeat nil is not a health confirmation receipt, and the next idle tick is
responsible for channel confirmation. An unsuccessful response is not a basis for survival, and the
unknown/no-retry policies of idle timeout 2 seconds, maximum lease time, input sequence, client/worker
authority check for each actual input, and lost ack are maintained.

The actually transmitted heartbeat is separately counted as `installed_input_heartbeat_timing_*` maximum
bucket. The existing `installed_input_timing_*` includes only real inputs starting from g118. Up to 7
fixed codes per window of 15 seconds each; an omitted heartbeat does not produce a measurement. The
response protocol and worker do not change. Measured values are not added up, and improvement in
physical device switching delay and maintenance of PIN input must be checked separately with a new
installation agent.

## See also

- [GetNamedPipeClientProcessId](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-getnamedpipeclientprocessid)
- [GetNamedPipeServerProcessId](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-getnamedpipeserverprocessid)
- [QueryServiceStatusEx](https://learn.microsoft.com/en-us/windows/win32/api/winsvc/nf-winsvc-queryservicestatusex)
- [Named Pipe Security](https://learn.microsoft.com/en-us/windows/win32/ipc/named-pipe-security-and-access-rights)
- [Windows Go service API](https://pkg.go.dev/golang.org/x/sys/windows/svc)
- [Windows service security objects](https://learn.microsoft.com/en-us/windows/win32/secauthz/securable-objects)
- [Service trigger configuration](https://learn.microsoft.com/en-us/windows/win32/api/winsvc/ns-winsvc-service_trigger_info)

## g173 cursor I/O extension

Cursor read and absolute cursor set share the existing authenticated lease,
sequence, binding, desktop scope, deadlines and failure recovery. No session,
process or desktop selector is accepted. Cursor set is refused while the worker
owns pressed keys/buttons. The native backend must validate the target against
its current display bounds. Missing cursor capability fails without fallback.

Requests remain 48 bytes. A successful cursor-read or move-with-position ACK
appends exactly eight bytes (two signed 32-bit coordinates) to the existing
24-byte response, emitted in one pipe write; other
ACKs retain their existing size. A truncated suffix, wrong operation/sequence or
lost ACK closes the channel without replay. Coordinates stay in the private local
channel and are never added to product logs or support exports. Agent and worker
must be updated together before enabling this capability in the product adapter.

Move-with-position applies relative motion and snapshots the resulting cursor
within one authorized desktop scope and one request/ACK roundtrip. A snapshot
failure after successful motion is outcome-unknown, never not-applied. The
ordinary agent uses the matching ACK position for return-boundary detection
without a second cursor request. Entry read/set/verification and rollback retain
their transaction semantics, with all cursor I/O delegated to the selected worker.

## g180 confined cursor placement

Protected entry adds `CursorPlacementPort` and local operation `opCursorPlace`.
The worker observes `GetClipCursor`, intersects its rectangle with current screen
bounds, computes a permitted target, sets the cursor once and reads it back within
one existing authorized desktop scope. It never changes confinement. The expected
target comes from the observed rectangle, independently of actual readback.

The 48-byte request still contains only the requested coordinates, sequence and
lease binding. A successful placement ACK has a private sixteen-byte suffix:
actual X/Y followed by expected target X/Y. The client validates the matching ACK,
and the agent compares actual position with expected target before committing
entry. Ordinary cursor read/move ACKs and their eight-byte suffix are unchanged;
truncated placement suffixes fail closed. Agent and installed worker must both
support this operation; no compatibility retry or ordinary-backend fallback is
allowed after a missing or failed ACK.

Placement is refused while the worker owns pressed keys/buttons. Cancellation or
invalid confinement before mutation is not-applied; lost ACK or failed cursor
readback after a successful write is outcome-unknown. The adapter retains pending
rollback ownership and rejects real readback mismatches. The prior-cursor snapshot,
commit, rollback comparison and protected lease retirement remain unchanged.
Coordinates and confinement rectangles do not enter diagnostics. Native PIN
reentry and clipping-related disconnect recovery require device validation.

Windows can adjust a requested position to keep it inside confinement; see
[SetCursorPos](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setcursorpos)
and [GetClipCursor](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-getclipcursor).

## g181 bounded cursor mismatch observations

`opCursorPlaceProbe` performs the same placement under the same lease, sequence,
pressed-state guard and desktop scope. Its successful ACK appends eighteen private
bytes: the existing actual/target coordinates, then `known` and `flags` bytes.
This adds no request, scope, write or roundtrip; the suffix shares the existing
response read. Ordinary placement keeps its sixteen-byte suffix. Agent and
installed worker must be updated together; an unsupported or lost ACK is never
retried using another operation or backend.

The client requests this variant once per tracked installed receiver entry, within
the existing 120-second/12-attempt collector window and a 64-request collector
cap across reconnect. Native port copies share a separate atomic 64-probe cap
for their worker lifetime. Untracked, source, expired or cancelled entries do not
request it. Zero metadata denotes an absent observation; malformed metadata is
consumed and dropped without changing the placement receipt.

Bits 0..5 mean target adjusted, readback matches target, confinement changed,
virtual-screen bounds changed, physical cursor matches target, and physical cursor
matches readback. `known` distinguishes an observed false comparison from an
unavailable query. The first two comparisons come from existing local values.
Only a mismatch queries confinement again, virtual-screen bounds again and
`GetPhysicalCursorPos`, once each in that order with cancellation checks. A failed
query remains unknown; it does not change input outcome or trigger another write.
Physical comparisons are recorded as a pair from one physical snapshot.

Only an `entry/mismatch` injection-failure record may export this comparison-only
observation. Logging copies it into the same failure record, and both local and
peer sanitizers validate its presence mask and flags. Positions, rectangles,
desktop/window identities and error text remain private. Sequential snapshots
cannot establish causality: physical movement, concurrent changes and coordinate
space differences still need device evidence. Matching placement and subsequent
ordinary pointer input add no diagnostic native queries. Entry rejection,
rollback ownership, uncertainty and protected lease retirement remain unchanged.

Physical-coordinate API contract:
[GetPhysicalCursorPos](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-getphysicalcursorpos).

## g208: Cancellation while waiting for input ownership

Client request serialization and the resident protected-lease gate now use a
zero-value cancellation-aware mutex. No polling loop or detached lock waiter is
created. The client starts its existing two-second budget before lock acquisition,
so lock, authority and pipe I/O share one deadline. A canceled waiter sends no
request, consumes no sequence and is classified NOT_APPLIED. It does not close
the channel owned by an earlier in-flight operation. Heartbeat still uses
nonblocking TryLock. Protected admission and preparation honor their caller's
deadline without changing lease identity, approval, retirement or image pins.

## g283: Preserve the failed capture operation

The authenticated 32-byte worker report writes version 2, retaining a closed
source-operation code and the original nonzero Win32 number when available.
Readers also accept version 1 with its original zero padding. Success reports
cannot contain failure metadata; unknown codes, invalid padding and uncertain
release reports remain rejected. These fields are diagnostic, not cleanup proof.
The service runtime's lastFailure.operation preserves the operation through
endpoint joins without exposing input, window names, paths or error text.

## g284: Final worker reports have their own write deadline

Capture readiness previously left its five-second control write deadline in
place. A source owner outliving that deadline could not deliver its final clean
retirement or detailed failure report, causing the supervisor to require recovery.
Capture, cursor-presentation and input workers now share final-report delivery:
a fresh one-second write deadline is set only after native owners and release
work have joined. It does not inherit caller cancellation or retry input. Deadline
setup or report delivery failure still requires recovery and retains the original
worker cause. Actual cleanup failures and missing receipts remain fenced.
The regression uses an already expired net.Pipe write deadline without sleeps,
Windows input, or service mutation; clean and failed reports must both arrive.

## g285: Preserve failures through the service recovery fence

Capture and regular input endpoints retain the authenticated worker failure and
concurrent channel-close failure when recovery is required. A remaining pressed
journal no longer erases the worker operation or original native error either.
The service still stops on uncertainty; no failed cleanup becomes retryable.

Missing/truncated/invalid final reports are classified as `worker-report-read`;
expiration of the existing final-recovery deadline is `worker-report-timeout`.
These service-local diagnostic labels distinguish absent recovery evidence from
a received native failure. They do not change the worker wire format, extend
deadlines, expose raw error text, or grant release proof. g284's reported B service
failure remains unresolved until its original operation or missing-report cause
can be observed; this diagnostic correction alone is not a runtime fix claim.

## g286: Bound native Raw Input busy reads before routing

B's g285 service recorded capture / raw-read / Win32 170 at
2026-10-13T11:03:52.6759082Z. The raw-read label included both GetRawInputData
and visitor desktop validation, so this receipt does not identify the exact API.
Failures now retain raw-size, raw-packet, or raw-desktop through the authenticated
worker report and service receipt. New numeric operation codes are appended;
existing codes retain their values.

Only GetRawInputData returning UINT(-1) with ERROR_BUSY may repeat the current
undispatched message query. It is limited to three calls per query, a ten-ms
elapsed budget and one-ms cancellation-aware waits. The in/out capacity is reset
before each call. No packet is routed until a complete, validated read succeeds;
the visitor is invoked once. Visitor, desktop validation, access denial, invalid
handles, malformed packets, buffered reads, input actions and cleanup are never
retried. Persistent busy reads still stop with the original stage/native cause.
Cancellation ends read-only work and native owners must still join as before.

The native wrapper retains the Go byte buffer across the syscall. Tests inject
native query outcomes without operating Windows input: busy on either query then
success delivers once, permanent/canceled failures never deliver, and a visitor's
ERROR_BUSY is not replayed. B's real service persistence and login transitions
remain an attended verification requirement.

## Capture native cleanup diagnostics after g286

B's g286 failure at 2026-10-13T11:44:43.2124663Z was capture / raw-mouse /
Win32 170, following desktop-switch/source-refresh. It was outside the detailed
raw-size/raw-packet/raw-desktop labels and is not evidence of a data-read failure.
Raw-window destruction and early raw-device unregister failures are now retained
in the native result. Fixed desktop bind/restore/close/thread-exit operation
labels survive source-component wrapping and authenticated worker reports.
Existing numeric codes retain their values; appended labels contain no desktop
name, handle, path, input content or raw native message. Cleanup failures remain
fatal and cannot become a successful desktop transition.

## g287: Dispose capture threads before desktop handle release

Installed source capture binds the same fixed, privileged Default/Winlogon
desktop on a disposable locked OS thread. A retained, non-inheritable kernel
thread handle is duplicated before desktop acquisition. After callback and native
owner cleanup, the goroutine returns without unlocking the thread. Its exact
kernel handle must signal termination within one second before the owned HDESK
is closed by the waiting parent. SetThreadDesktop is not used to restore these
terminated capture threads. Borrowed original handles are never closed.

Unconfirmed thread exit retains the possibly attached desktop until process
retirement and reports desktop-thread-exit/ErrCleanup. Native window/hook release,
CloseDesktop and thread-handle close errors remain fatal; thread exit cannot erase
callback, panic, Goexit or cleanup failures. Ordinary injection and presentation
retain their restoration policy and token/installation/lease checks are unchanged.
Native desktop current/open/name/activity/bind/restore/close operations have fixed
diagnostic labels, so raw-mouse cannot hide the particular failing desktop call.

Deterministic tests gate handle close on exact thread exit, retain all cleanup
causes, and cover canceled, panicking and Goexit callbacks. A Windows test pins
and joins a real disposable thread without creating windows, registering input,
injecting input or changing desktop. Ordinary processes remain rejected from
protected capture. B's actual service-maintenance result remains unverified.

The raw-read busy tests now inject a clock and wait outcome: scheduler oversleep
must retain the original busy failure and never extend the ten-ms elapsed budget.
Production retry limits and delays are unchanged.

## g288: Separate agent retirement notification from native cleanup proof

B's g287 service survived ordinary use for over six minutes, then failed during
lock at 2026-10-14T07:14:19.3335601Z with capture and no operation/native number.
The precise g287 branch remains unconfirmed. A reproducible source-worker path
promoted a failed final sourceStop reply to ErrRecovery even after native capture
and sender retirement succeeded. A disappearing agent pipe could thus stop the
service despite its separate authenticated control channel remaining usable.

Finalization now joins both capture and sender results before deciding recovery.
Only a fully clean known transition may avoid ErrRecovery. A failed final agent
notification is reported as source-retirement-write on the separate service
control pipe, without inventing native cleanup uncertainty. The agent still
fails its unacknowledged operation and may reconnect; no input is replayed and
no new lease is authorized by this notification. The service's child report,
owned-process retirement and channel-close requirements remain independent.
Missing service reports, thread/join/native cleanup failure and close uncertainty
remain fatal. Authorization and desktop gates are unchanged.

Fixed source-capture-join/source-sender-join/source-command-loop/retirement-write/
channel-close labels are appended to existing report codes. The actual report
writer now accepts those fixed worker operation wrappers, retaining a deeper
native source operation when present. No raw error text, keys or paths are saved.
A real paired-pipe test disconnects the agent, exercises both final packet modes,
and passes the result through the independent report reader/service decision.
Failed cleanup and sender joins still fence that same path. B's attended lock,
PIN and login transitions remain required to establish whether g288 fixes the
reported failure.

## g289: Actual lease entry preempts optional preparation

One matched g288 installed handoff retained 114982us of preparation overlap in
its lease-admission mutex wait. Actual entry now publishes priority and cancels
the current optional preparation before acquiring that same mutex. Preparation
rechecks priority after publishing its cancellation owner, closing the race
between the first check and entry. New hints cannot queue ahead of pending entry
or shutdown. The mutex continues to join preparation and fence installation-pin
disposal; cancellation never substitutes for cleanup completion.

The authenticated service watches only the otherwise-unused preparation channel
while constructing an unbound console. Peer EOF or unexpected extra data cancels
that construction. Its native builder and the watcher are joined before another
request is accepted. A completed candidate that lost cancellation is closed;
close uncertainty remains ErrRecovery. The normal successful path interrupts and
joins its watcher before writing the unchanged preparation receipt. No peer byte
can choose a process, desktop or command, and no input/lease authority is added.

Deterministic tests first reproduce entry waiting on optional work, then verify
entry-triggered cancellation cannot bypass gated cleanup. Paired-pipe tests cover
peer disconnect, extra bytes, success receipt and preserved recovery errors.
The existing warm-child expiry, claim, trust, bootstrap and service fences stay
unchanged. B's actual latency and lock/PIN continuity require an attended test;
g288's separate native SendInput delay is not addressed by this scheduling change.

G331 narrows this cancellation policy for an already-approved entry. An existing
authenticated preparation with at most the original 300ms budget remaining may
finish without renewing its deadline; the entry then independently claims the
service candidate through the ordinary lease bootstrap. This avoids destroying
and restarting a child already being constructed. Missing/expired/long deadlines
retain immediate cancellation. Shutdown and caller cancellation still cancel
immediately, and pending entry still fences new hints. Native cleanup and image
pins remain joined under the same admission mutex. A failed preparation still
uses ordinary lease fallback; waiting for its remaining budget can cost up to
300ms before that fallback. `OpenLock` includes this readiness wait because the
same preparation still owns the admission mutex, and its preparation overlap
remains a subset, not an additional duration. The fixed preparation-joined event
records waiting for completion, not successful reuse; the service's startup
decision owns the latter. See the g331 engineering evidence for reproduction.

### g462: Separate idle construction from approved-entry waiting

The optional receiver now allows 750ms for the existing authenticated preparation
request, matching the local preparation API's existing upper bound. An approved
entry still waits at most 300ms for useful construction before canceling it.
Shorter original deadlines and shutdown cancellation remain in force. Cleanup
still owns the admission mutex until joined, so native retirement can extend
elapsed admission beyond the preparation wait; it is never skipped to meet a timer.

The g461 field sample contains repeated missed hints before two cold entries;
those entries spent 279–361ms on service child launch/connect alone. A 300ms
whole-request budget can discard useful preparation in that range. The fixed
missed event does not identify each request's failing stage, so this is a bounded
fix for a reproduced cancellation mechanism, not proof that every field miss had
that cause. Warm lifetime, claim, request cooldown, trust, bootstrap and ownership
are unchanged. No background renewal or peer protocol change is introduced.

Deterministic tests cover 500ms construction, the 750ms idle deadline, reuse after
250ms of prior work, the separate 300ms entry cap and joined delayed cleanup.

## g292: Keep capture off Go's non-terminating startup thread

B's g291 capture failure reported desktop-thread-exit without a native number.
The existing real Windows retirement test reproduced the same one-second failure
locally. Go runtime.mexit parks its initial OS thread (m0) instead of terminating
it. Returning from a locked capture goroutine on m0 therefore cannot signal its
retained kernel thread handle, even when capture cleanup has completed.

Package initialization records the startup thread identity. The capture launcher
locks its candidate thread before selecting it. If it is the startup thread, a
guard retains that lock until a replacement goroutine has locked another native
thread; the guard acquires no desktop, window, hook or input state, then unlocks.
The replacement retains its lock through exit and the existing exact-handle
termination proof still gates HDESK release. No timeout or cleanup fence is
removed. WAIT_TIMEOUT now preserves ERROR_TIMEOUT instead of an unnumbered error.

The original native-thread regression failed before this change and passed 100
times afterwards. Tests assert that no capture scope uses the startup thread;
they create no Windows input or capture windows. Actual A/B transitions remain
an attended check after both failed services have been safely replaced.

## g292: Distinguish retired capture from a failed forwarding command

A's paired g291 receipt at 2026-10-14T10:39:56.1116272Z reported capture /
source-command-loop. The finalizer previously added ErrRecovery to every command
or forwarding failure, even after native capture and the sender had both joined.
A source-only forwarding pipe owns no remote injection journal. Its failed
command still fails, but is not evidence that the native owners remain active.

Only the source writer marks its own forwarding/authority failures. The finalizer
requires independently clean native retirement and a joined sender with only
marked forwarding failures or known transition causes. It retains command-loop
and sender failures in the authenticated service report without promoting them
to native recovery uncertainty. Unknown sender failures, cleanup/join timeouts,
ErrRecovery, native cleanup errors, missing reports, process retirement and channel
close failures keep their existing service fence. No input is replayed.

Final sourceStop/sourceRetired packets communicate native retirement proof rather
than successful execution of a preceding command. The original command rejection
and the separate failed service report remain intact. Such proof authorizes no
input or desktop; the agent may refresh its source hook only under its existing
peer/session/installation gates.

Tests run the real source sender against a lost-authority/disconnected pipe,
verify suppression is inactive after join, then pass its result through the
worker report reader and service decision. They also verify that native/sender
cleanup failures and an independent channel close failure still stop the service.

## g293: Keep authenticated negative boundary queries nonfatal

A's paired incident shows boundary_admission_failed and network disconnection at
2026-10-14T10:39:56.082Z before the service's source-command-loop failure. The
source adapter erased the distinction between an explicit authenticated negative
query response and lost authentication/transport. The ordinary boundary gate
already keeps ErrBoundaryInspectionUnavailable nonfatal and grants no movement.

Only the matching, validated sourceAdmit negative reply is mapped to that existing
temporary query-unavailable result. Empty/lost replies, invalid sequences, wrong
operations, transport/authorization failures before a response and recovery errors
remain fatal. A fresh motion may request a fresh inspection; no query rejection
is promoted to allowed and no activation or input is replayed. Native desktop
cleanup failure during a source command explicitly retires the worker with
ErrRecovery; rejection handling cannot leave an uncertain native owner serving.

Tests cover negative and then successful queries on the same source owner using
the actual packet codec and request gate, with zero activation epoch throughout.
They retain the existing invalid-reply retirement and peer orchestrator recovery
tests. The historical g291 query failure lacks native detail, so its exact native
cause remains unknown; these fixes address the observed failure propagation.

## Source cleanup proof after g293 review

The full Windows/Go 1.26 repository reproduced two review failures: an internal
source sender remained blocked after lease expiry yet retirement/report status
was successful; a joined cancellation erased an independent cleanup error.
SourceSession now marks every independent cleanup timeout with
ErrSourceCleanupIncomplete, including interrupt, sender and failure callback
join. That marker survives lease expiry and source transport wrappers and keeps
retirement status failed and service report recovery-required.

Only an error tree consisting entirely of expected cancellation is normalized.
Generation changes no longer erase arbitrary errors: control's explicit unsent
source-action marker is shared by peer and protected source writers, and only
that pure marker may be discarded after the generation changes. No transport
failure or joined sibling inherits the marker's safe-disposal meaning.

Tests use actual SourceSession and final report writer/reader. They hold a sender
past expiry, interrupt/failure callback past the independent cleanup deadline,
and combine cancellation, discard and cleanup failures. Fixtures release and
join their intentionally blocked work. Clean expiry and genuinely unsent stale
actions remain normal; no timeout budget, journal or service fence is weakened.

## Preserve source reader, command and negative reply outcomes

The command reader now joins a terminal error channel before the native final
report. Validation/authority failures and external EOF, truncation or timeout
are retained independently of worker cancellation. Its private cancellation
context interrupts only the exact overlapped read and leaves the duplex writer
available for final retirement. A native-pipe test verifies cancellation, final
writing and subsequent reading without replacing or closing the channel.

Only the producer's actual GUI-inspection marker after a returned desktop scope
can generate a retryable sourceAdmit rejection. Authority, protocol, cancellation,
inactive desktop, callback and cleanup failures cannot inherit that meaning.
Cleanup uncertainty retires the worker before a query rejection is written.
The first safely rejected command is retained separately from continuation;
reply delivery failures join rather than replace the executed operation error.

Normal receive, EOF and deadline/cancellation races share one reply consumer and
one matcher. A buffered negative reply remains a rejection, and a buffered wrong
reply remains a protocol failure. Neither may be consumed and discarded before
a second read. Tests cover all three races and the actual Windows sourceClient
with an ordered write barrier, preserving zero activation epoch for queries.

Reader diagnostics carry only closed operation codes: EOF, truncated, timeout,
closed, invalid, authority or other read failure. They survive the authenticated
final service report. Missing input reports likewise distinguish EOF, truncation
and invalid data without changing the recovery fence; the exact owned process
exit observation still occurs before job cleanup. Unknown numbers remain unknown,
and no private exception text or input content is serialized. Numeric child
report operation codes are appended so existing code values do not change.

## g297: Coalesce desktop refresh during protected capture startup

The g296 paired collection `6261840b98e20a1cbee3939bdac89380` retained
service READY on both machines but recorded B's desktop switch, full session
reconnect, then a source refresh failure during the new owner's startup. The
service start times did not change. The first full reconnect's refresh-refusal
reason was absent because those fixed event codes were missing from productlog's
allowlist; no specific refusal reason is inferred from that absence.

A verified idle refresh now fences readiness immediately but coalesces events
while a protected owner is still starting. The existing bounded startup finishes
before the readiness callback requests native retirement, so cancellation does
not sever the startup IPC before its sourceStop proof can be read. Only the
replacement may resume capture. Ordinary shutdown still cancels immediately;
startup failure, failed retirement and joined cleanup errors remain failures.

Tests hold startup behind a barrier, deliver duplicate desktop-switch events,
then verify exactly one replacement, one readiness notification and no readiness
from the old owner. A joined cleanup failure prevents replacement. The existing
active-owner and physical-press fences remain unchanged. Fixed refresh refusal
codes (active_owner, capture_busy, unavailable) now survive sanitized export;
input contents and private error text are not added. Hosted tests do not establish
whether the first observed lock reconnect is resolved on real machines.

## Capture-thread failure evidence

The original `desktop-thread-exit` fallback remains valid for old or unknown
evidence. New native failures distinguish pin, wait and close in the existing
operation field. The suffix `startup` means the owning thread matched the
startup thread; `other` means it did not. Wait failures distinguish timeout,
failed Win32 call and unexpected state. A handle-close failure also preserves
the preceding wait result, including signaled. These are closed operation codes
appended to the authenticated report vocabulary; existing numeric values and
the 32-byte report layout do not change. Actual thread IDs and handle values
are not serialized. Pin has no wait result because no wait occurred.

Classification does not change exit proof, the one-second wait, desktop retention
on unconfirmed exit or cleanup fencing. Native error numbers remain separate
and are preserved through the worker report, service receipt and sanitized
support. Tests cover actual invalid-handle wait/close, all bounded operation
codes through report and export, plus successful real-thread retirement with
one and multiple Go scheduler processors. No native input is generated.

## Bounded source lifetime summaries

Each source child now reports command-result class, reader terminal cause,
capture result, independent sender/Interrupt completion, retirement delivery
and the final authenticated report status. Completion bits are set only when
the cleanup owner actually consumes each operation's result; returning from
SourceSession is not sender join proof. A timed-out Fail callback can still
produce recovery-required with both sender and Interrupt joined. Safe command
rejection, clean native retirement and a failed command report remain separate.

The fixed 32-byte report uses version 3 and an explicit source-mode byte for
these six bounded enum bytes. It never aliases source evidence with completed
input counts or pressed-journal recovery counts. Versions 1/2 keep their
original interpretation. Unknown enums, reserved bytes, contradictory successful
reports with incomplete joins, and source metadata on an injection lease are
rejected. The same-revision installed worker/service image checks are unchanged;
old services cannot consume version 3. This internal report change requires a
new protected-service build before device verification.

The service stamps each received source summary once with its own time and
publishes immutable history without taking the persistence mutex or doing disk
I/O on the source endpoint. Existing policy observations (or the final service
record) persist at most 16 summaries plus a saturating lifetime total in LOGIN-RUNTIME.
The reader's maximum document size grows from 2 KiB to 16 KiB for that bounded
history. State polls do not generate entries, persistence failure does not mark
an unwritten entry saved, and later service decisions retain prior failure and
source history. This is diagnostic history, never authorization or release
proof. A missing/invalid report continues through the existing recovery fence
and worker-exit observation rather than fabricating completion fields.

Tests exercise the actual stalled-sender lease-expiry path through the new
report, independently stalled Interrupt, command/reader outcome separation,
legacy reports, malformed source reports, immutable bounded persistence,
failed saves and sanitized support. No key/PIN content, identifiers, coordinates
or raw error strings are added. Device validation remains pending.

## Session termination provenance

The ordinary agent records `session_end_detail` once for the cancellation
trigger before joining workers, then one result for each failed/canceled
component after every worker joins. Each result retains its own observation
timestamp, fixed component/fault code, cancellation/timeout/closed flags and
original numeric native error when available. A later socket or cleanup error
cannot overwrite the trigger record. The lease watchdog marks its local
connection interruption and component explicitly. Recovery fences and error
propagation are unchanged.

The logger attaches the last local lifecycle event and its age plus the last
announced normal/protected/receive-only capture mode. Existing build, run and
connection correlation identifies the originating PC and session in paired
diagnostics; host clocks are not assumed synchronized. Lifecycle metadata
records observations, not an inferred PIN-screen phase. Unknown observations
remain unknown. Export revalidates all fixed vocabularies and drops malformed
details. No error text, desktop/window name, PIN, key or clipboard content is
recorded. Tests cover a canceled session with late native cleanup failure and
sanitized export of both valid and malformed summaries. A successful device
test remains required before claiming the observed disconnection is fixed.

## Observed input desktop

An installed input worker samples a fixed Default/Winlogon/unknown class only
inside the authorized desktop callback, after native activity validation. The
class comes from its exact verified bound handle, including the current binding
after an interactive switch. It is cleared before each operation; a rejected
scope cannot reuse the preceding operation's observation. It never selects a
target, authorizes input, or infers desktop identity from a passkey dialog name.

Internal ACK versions 8..14 mirror layouts 1..7 and use two high certainty-byte
bits for this independent diagnostic class. Packet sizes, cursor suffixes,
read/write counts and request bytes remain unchanged. Decoding removes the
metadata before applying every existing status/certainty check. Unknown class
values discard the observation without changing the input outcome. Installed
agent/service image matching remains mandatory; old workers are not mixed with
the new codec.

Only matching authenticated responses emit fixed `installed_input_desktop_`
default/winlogon events, once per observed transition, capped at 32 per lease
plus one limit event. Existing run/connection correlation identifies the input
worker route. No PIN, key/button value, arbitrary OS name, handle or path is
exported. Tests cover every legacy ACK layout, one-byte reads, following-frame
alignment, native handle provenance, scope rejection after a successful input,
foreign ACKs, bounded observations and sanitized export. Runtime validation
of actual lock/PIN transitions remains a separate device-test requirement.

## Nonqueued source maintenance

The protected source's periodic heartbeat used to start its one-second budget
before acquiring the IPC mutex. A concurrent cursor/capture command could hold
that mutex until the heartbeat context expired. No heartbeat frame or sequence
was sent, yet the resulting authority error terminated the source and entered
full recovery. A regression test reproduces this old behavior with sequence 0
and no native input or service mutation.

Heartbeat polling now tries the same mutex without waiting. A busy owner skips
that poll without sending a frame, changing the epoch, or renewing any deadline.
After acquisition the heartbeat gets its original one-second I/O budget and
keeps the existing exact ACK, authority and cleanup checks. Actually attempted
protocol/ACK failures remain fatal. Other capture/cursor/stop commands retain
their existing serialization and retirement proof requirements. One fixed
deferred event per owner and a failed event on terminal heartbeat failure make
this decision observable. A canceled owner sends no maintenance; an already
started heartbeat still finishes within its original bounded response policy.
The device failure that motivated this fix remains unproven until retested.

## Persistent installed source selection

Generation 303 selects the verified installed capture backend on Default as well
as protected desktops. g302 B recorded `installed_source_refresh_capture_busy`
at its lock transition while the medium native source was selected. The existing
activation/physical-press gate refused replacement and the lifecycle owner
restarted the connection. A subsequently recorded a medium-source shutdown-post
failure and restarted its agent. This is separate from g301 trust freshness
expiry; g302 did not record a trust expiry during that lock failure.

The medium sender now has no duplicate native physical-input ledger when an
installed capture backend is available. Native capture, physical-press admission,
cursor ownership and desktop verification remain in the existing authenticated
worker. Idle desktop replacement still requires native/sender retirement proof,
and active forwarding and uncertain cleanup retain their existing refusal paths.
Failure to start the installed owner does not fall back to medium capture.
Without an installed source, the existing native/receive-only behavior remains.
The now-unreachable foreground polling promotion loop is removed. The regression
test starts with Default selected, refreshes the same sender across a simulated
lock, and verifies that the worker's pressed-input rejection remains in force.
Actual two-PC transition continuity and input latency require device validation.

## Input failure evidence persistence

The g321 paired collection `1916e0711a2c227e59d5452ffa52d526` records a B
desktop transition followed by a matching negative input response, an unknown
move outcome and session termination. Both service snapshots remain READY.
This is not an ACK read timeout: the client reached its negative-response path.
The precise worker phase is unavailable because the product logger omitted the
four worker phase codes and five ACK read failure codes from its allowlist.
Those fixed codes now survive both persistence and sanitized support export.
The regression covers the real logger-to-export path and rejects dynamic codes.
This repairs missing evidence; it does not establish which native call caused
the observed disconnect or change input outcomes, retries or timeout policy.

## Source writer authorization admission

The g322 collection `39181c41af1ab2c6b69995912dcc036a` records B's desktop
transitions without a negative input ACK, followed by A's source heartbeat
response failure and B's remote EOF on the same connection. Both services remain
READY. Earlier A source failures also occurred before the lock/PIN test.

Source input, return and command-response writes previously held the shared
writer mutex throughout their full WTS/SCM authorization query. A blocked query
therefore prevented an independent authenticated heartbeat response from being
written. The regression reproduces this for all three frame classes.

Full authorization now precedes immediate TryLock admission. If another writer
owns the gate, that proof is discarded: the caller waits for the gate to become
available and repeats full authorization before trying admission again. Under
the gate the pinned owner's presence and the original source generation callback
are rechecked before assigning a sequence and making the single bounded write.
No input frame is replayed, no heartbeat authorizes input, and request/lease
deadlines and retirement proofs are unchanged. This removes a reproduced source
of heartbeat head-of-line blocking; its role in the device incident still needs
device observation.

## Source command authorization admission

The g323 snapshots created at 2026-10-16T16:39:11Z (A) and 16:38:48Z (B)
record A's source reader timeout at 16:38:45.553Z, then B's lease heartbeat
timeout at 16:38:47.737Z. A also records heartbeat dispatch failure and trust
freshness expiry. Both service snapshots remain READY; A's agent is FAULTED.
These snapshots do not prove what first delayed scheduling or native queries.

A separate deterministic regression reproduces a remaining blocking path:
the medium agent held the source command IPC mutex and published command demand
while performing full service authorization. A slow unsent SCM/WTS query
therefore suppressed every periodic heartbeat even though no request was in flight.

Non-stop command authorization now runs before publishing wire demand or taking
the IPC mutex. Admission requires immediate TryLock; contention discards the
proof and requires full reauthorization outside the mutex after the existing
request finishes. A local proof is single-use and bound to the exact owner/op;
the pinned service owner is rechecked under the gate before writing. Stop keeps
the existing pending-response drain and independently confirmed retirement path.
An expired unsent query consumes no sequence or epoch and does not close the
healthy owner; one fixed command-preflight-expired event per owner preserves
that evidence without input values. Native checks cannot be interrupted, but
no longer monopolize the wire while blocked.

Regression tests verify heartbeat progress during slow authorization, fresh
authorization after a contended request, exact owner/op and single-use proofs,
exited owner rejection and canceled unsent commands. Existing request deadlines,
worker idle bounds, trust freshness, negative ACKs and uncertain-input handling
are unchanged. Actual two-PC recurrence and latency still require observation.

## Source command failure identity

The g324 collection `ff717e78fe862fc28cc637398fdbaff0` contains A's source
response failure at 2026-10-16T16:55:57.234Z and B's subsequent remote EOF.
A's later source report says reader cancelled and retirement delivery failed;
both services remain READY. The old phase-only diagnostic cannot identify
which command was outstanding or whether its response was rejected, cancelled,
timed out, malformed, or lost when the channel reader ended. Reader completion
does not itself establish process exit; simultaneous signals identify the
observed wait outcome, not an independently proven native cause.

Failed calls now emit an allowlisted protocol-operation class and response
observation beside the existing phase and timing samples. A buffered response
is still consumed once before a competing cancellation/timeout/EOF signal;
matching negative replies remain distinct from missing or foreign replies.
These events contain no input values, coordinates, arbitrary errors or paths.
They do not change request budgets, outcome handling or retirement proof.

## Independent source boundary sender

The source worker's native command dispatcher also sent advisory boundary
batches. Although writer authorization no longer held the wire mutex, a slow
boundary WTS query still occupied the dispatcher before it could execute and
acknowledge a queued activation/admission/cursor command. Command priority at
queue selection could not preempt that synchronous query already in progress.

A single source-owned sender now drains the same bounded 64-packet advisory
queue in batches of at most 16. The native dispatcher handles only commands and
local return requests. Every batch retains full authorization and the same
shared binding/sequence/write mutex; observations within the queue and frames
already written retain their order. A command ACK can overtake an unsent advisory
batch. No key/button actions, native grants or command ACKs enter that batch.

The sender cannot write before startup acknowledgement. Cancellation stops new
batch admission; the worker joins its in-flight sender along with native capture
and the action sender before transmitting final retirement. Real sender errors
remain part of the final result. Synchronous native authorization remains
uninterruptible, so an unfinished query cannot be reported as joined retirement.

Tests hold real writer authorization behind a barrier and verify that the
dispatcher still delivers an exactly sequenced activation ACK before releasing
the advisory batch. Other tests cover batch order/size, queue closure, and
cancellation without premature sender completion or later queue consumption.
This removes an inspected blocking path; the g324 field incident's outstanding
operation is unknown and still requires the new command-failure observations.

## Source activation execution admission

G332 activation frames retain pinned agent/service presence checks at read
admission, then require the existing protected command desktop's full live
authorization immediately before native work. This removes one repeated full
WTS/SCM check from that single command's pre-queue path; native boundary guards
and other commands' read-side checks remain. The private source reply's three
reserved timing bytes are activation-only, bucket-validated observations;
matching negative replies retain their outcome and foreign replies cannot
publish worker timing. See `docs/engineering/g332-source-activation-admission.md`
for the measured baseline, scope/apply boundaries and compatibility constraints.

## Batched receiver cursor entry

The installed entry path takes the pre-write cursor snapshot, performs the
existing confined placement once, and reads back its effective target in one
authenticated request. The worker checks the same sequence, lease, pressed
ledger and desktop scope as other cursor operations. This removes one pipe
roundtrip and one client admission without skipping live authority checks.
The private response carries the snapshot, effective target and readback;
coordinates are not diagnostic fields. Legacy standalone placement is retained.

A failed snapshot is not-applied. Once placement might have begun, a missing
ACK remains outcome-unknown: the caller retains an unverified pending entry,
does not replay, and cannot restore a guessed previous position. A successful
mismatch retains the actual snapshot/readback for the existing conditional
rollback. Snapshot and placement may still wait in Windows; batching is not
evidence that the observed multi-second tail has been eliminated.

The timeout constant is unchanged, but batching changes its unit: the snapshot,
placement and ACK share one original request budget and the worker's remaining
idle deadline. They do not each receive a new two-second budget as the two
separate g319 requests did. A slow snapshot can exhaust the placement budget;
the next native write still checks cancellation, and a write that completes
after expiry may have an unconfirmed ACK. That case stays outcome-unknown, with
no guessed rollback or replay. One authorized scope is not an OS-atomic desktop
transaction: a desktop switch may occur while a native call is executing.

Regression tests use a virtual clock to spend 1.95s in snapshot and cross the
original deadline during placement, as well as exhaust the whole deadline in
snapshot. They verify the same deadline at both operations, no renewal, and no
published rollback snapshot on lost ACK. A separate worker test applies the
placement once before dropping its ACK. Entry and entry-probe opcode tests also
cover matching desktop-transition drains, foreign ACKs, incomplete writes,
hard stop, manual cancellation and immutable caller/lease expiry. These checks
do not substitute for installed-version matching and real lock/PIN testing.
