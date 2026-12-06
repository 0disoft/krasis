# ADR 0069: Service ownership of pre-sign-in connections

- Status: Accepted; runtime integrated in g262, physical reboot acceptance pending
- Decision date: 2026-10-10
- Related: ADR 0036, ADR 0038, ADR 0064, ADR 0066, ADR 0068

Time-limited v1 approvals and certificate pin policies will remain in place for existing approvals. For
permanent v2 authorization/role key-based certificate renewal from g263, ADR 0070 replaces this part.

## Problem

The existing Windows automatic start was HKCU Run's automatic start upon user login. The `KrasisInput`
service, which starts automatically upon booting, only handles Protected Input and does not create a peer
connection. Successful Chrome PIN window control after logging in and entering LogonUI immediately after
reboot are different acceptance criteria.

[Deskflow Windows watchdog](https://github.com/deskflow/deskflow/blob/master/src/lib/platform/MSWindowsWatchdog.cpp)
uses a structure where the service runs the core with the winlogon token of the active session and manages
it again when the session changes. Krasis also expands to own a connection agent with limited services
instead of launching the GUI before logging in.

## Implement Lifetime Management

`internal/loginagent` is the basis for reading the user presence of an active physical console and
managing the separate service connection owner. WTS inquiry uses only fixed session/information types and
releases the return buffer. The user name is only determined as an empty value and is not included in
logs, diagnostics, or return structures. API Inquiry failure is not considered a logout. User lockout and
UAC are user sessions and do not start the owner before a new login.

g267 treats `WTSActive` of the logged in active session and `WTSConnected` to which the client is
connected as physical console candidates. In both cases, you need to check the actual active console,
local protocol, completely empty user value and the same session before and after the query, resulting in
`BeforeLogin`. If there is a user value, it is treated as an existing user session. RDP · Connecting ·
Disconnecting · Inquiry failure continues to not start. Reference:
[Microsoft WTS_CONNECTSTATE_CLASS](https://learn.microsoft.com/en-us/windows/win32/api/wtsapi32/ne-wtsapi32-wts_connectstate_class).

The service records the start time, most recent console/authorization decision, last child startup result,
most recent failure step, and obtained Win32 number in the fixed protection path `LOGIN-RUNTIME.json`. It
is saved only when changing states and does not include user name, SID, input, screen, or address. Logging
failures do not change permission checking. Diagnosis transfers this record to `loginRuntime` and
classifies incorrect values as incomplete. Retains recent startup failures even after logging in. The
record is a past decision and is not evidence of a current connection or actual entry success.

The owner requests startup only when there is both a verified machine-specific grant identifier and a
console before logging in. This identifier itself does not have execute or input permissions. The actual
startup backend must separately verify the fixed installation image, machine-specific authorization,
console, and child token.

Login, console change, grant change/release, observation failure, and call cancellation cancel the life of
the existing worker. Stop is executed in the 5 seconds cleanup context that has not been canceled, and the
next worker is allowed only after confirming that input/connection cleanup is done. Failure to organize
will permanently block the owner. A startup failure or unexpected worker termination will not result in a
rerun by polling the same grant/console. It also handles logins during startup by rereading the console
before and after startup.

## Read machine-specific approvals and current policies

`krasis-install --prepare-login PEER` with administrator privileges selects only one device that is
currently saved as a reconnection target for the execution account. The user, counterpart role, device,
and transport certificate fingerprint, input allowable upper limit, and expiration not longer than the
certificate are stored in the fixed approval record. The record contains no private key, executable file,
command, or path, and does not include an installation version fingerprint. Therefore, code updates alone
do not require reapproval.

The file is saved by writing, synchronizing, closing and atomically moving the pending file protected in
`%ProgramFiles%/Krasis/LOGIN-GRANT.json` after obtaining the existing installation lock. An existing
Protected Input must be installed, and if an installation transaction remains, it will be put on hold.
Reuse the file's administrator/SYSTEM ownership·DACL·real handle·reparse/hardlink verification. The
release command deletes only the corresponding record under the same lock and confirms its absence. If the
verification/closing result after writing is unclear, it is not marked as successful. If pending files
remain in the boot query, previous approval records are also not used. Explicit setting cancellation only
removes the approval record and this pending file and checks for the absence of both.

The profile location of a service is determined by the protected Windows ProfileList. The initial staging
must match the KnownFolder LocalAppData of the current account; redirected LocalAppData is not currently
supported. Verify that the original user/SYSTEM-only DACL is read-only. Normal callers can only select
their own SID, and SYSTEM must only use SIDs selected from the protected authorization record. Do not
change the current user verification policy or grant access to other users.

Read existing certificate and trust information within the original identity·trust lock. Certificate
creation, renewal, ACL modification, and pairing restoration are not performed. If the
configuration/reconnection file is missing or damaged, it is not allowed by default. Manual disable,
disable autostart, change alias/fingerprint/role, revoke trust, replace key, and expire will break the
boot connection and cross the current inbound allowance with the upper limit of the record. This test
requires the actual runner to connect to the connection/lease approval and observation loop.

Setting preparation CLI returns `configured`, `active:false`. The result of saving settings is not
displayed as the current connection success. Starting with g261, the service uses this setting. Currently,
the user UI does not yet expose the connection option before logging in.

## Run before login primitive

Service-only `launchLoginConsole` rereads fixed installation, whether SCM is running, current physical
console, protected authorization records, and original user policy before startup and immediately before
child resume. Regular workers continue to use `--input-worker` / `winsta0\default`. Before logging in, the
worker can only select separate fixed mode `--login-worker` / `winsta0\Winlogon` and cannot select the
execution path, command, or desktop through IPC. It is connected to a child entry point and a service
loop, and genuine service authentication cannot be passed simply by executing the command directly. Before
logging in, child reads the entire fixed installation to independently check the two image pins and
distinguishes them from the general input child's partial installation loading/agent-image delivery path.

In both paths, children are created in a suspended state and placed in Job upon creation. Confirm the
actual SYSTEM·UIAccess·System integrity·session·image of the child and then resume. A startup failure
terminates the owning Job and waits for the actual process to terminate. Preserve recovery errors if
termination or handle cleanup is unconfirmed. `ConsoleWorker.done` closes only after Job, process, and
image pin organization are all successful.

## Limited connection runner

`loginagent.RunConnection` only receives the protected grant reader and desktop input port provided by
service-child bootstrap. Check the entire selection fingerprint of the protected grant and the console
before active login, and use TLS 1.3 mTLS with a single peer read from the existing profile. Each
handshake checks the partner's certificate, role, general input ALPN, current grant, and profile, and
session ticket resumption is not allowed. Select the listener/dial path that suits both roles. The address
reuses the verification of the current private/loopback connection profile.

Manual release/authorization deletion/unconfirmation/login/session change/trust withdrawal/certificate
change/expiration/address/batch/input permission change blocks new handshakes and leases. During
connection, the session is canceled by policy observation for 1 second and waits for the supervisor to
clean up the existing input and terminate the listener. Reading the policy file is not performed for each
input event. Changing the screen size also breaks the connection. pairing·clipboard·update·discovery·user
management API·trust modification·Do not register certificate renewal. The TLS key is not returned as
diagnostics or JSON.

`RunInstalledLoginConnection` creates a Winlogon input port and source hook with the session, approval
fingerprint, and actual service proof of the genuine service bootstrap and connects to this runner.
Re-check the original authorization/console in Start, Create source hook, and Activate boundary.

## Service and child authentication/organization handshake

The dedicated SYSTEM-only pipe `Krasis.Login.Worker.v1.<pid>` is used for pre-login execution. The service
prepares the suspended child, creates the first instance of the pipe, and verifies that the actual kernel
client PID is the same as the owned child. The child authenticates the static installation image, SCM
configuration/PID, and actual pipe server before reading any control frames. For both services and
children, before logging in, check the console and the original policy again just before activation.
Session·Authorization selection Fingerprint·32 byte random number nonce are confirmed with each other
using a fixed length frame. Keys, authentication data, paths, commands, and input values are not
transmitted in packets.

A cleanup request carries a runtime cancellation. The child sends a clean receipt only after the runtime's
input/network cleanup has been returned and the control reader has also joined. Invalid stops, missing
pipes, runtime failures, and cleanup failures result in failed or recovery errors. The service does not
succeed simply by receiving a clean receipt, but also retrieves the owned Job, actual process, and image
pin. The termination response is limited to 3 seconds, and the native recovery wait is limited to 1
seconds. If the response after the activation write is unclear or this cleanup fails, the next owner is
blocked.

`launchLoginConnection` is the Start backend of the service owner, and the EXE's fixed `--login-worker`
entry point is connected to `RunInstalledLoginConnection`. Even if there is a conflict between runtime
termination and parent console observation, a cleanup receipt can be received if the correct parent sends
Stop within up to 1 second. Absence of Stop, incorrect binding, or loss of pipe is a failure, and a clean
receipt is not sent simply by voluntarily terminating the runtime. A quick user login immediately after
activation may interrupt Winlogon preparation. A dedicated no-input preparation indication is left only if
no input/network callbacks were initiated and no desktop cleanup failed. This mark must also have a stop
of the correct parent to be processed as clean retirement. This mark is not added to permission errors or
unconfirmed input results during execution.

## Automatic service startup and user input handoff

Maintain the existing SERVICE_AUTO_START settings in the installer and connect `runInstalledLoginService`
to the service execution loop. The service first owns the first instance of a genuine normal pipe, stores
a ready record, and then starts the login owner. This pipe is passed straight to the regular accept loop,
leaving no gap between readiness storage and endpoint ownership. The existing installation image, actual
SCM process, and child certification inspection are maintained.

250ms Console/acknowledgment observation and general input lease admission are serialized on the same
gate. After authenticating the general agent, check the user session, check the pre-login worker's
Stop/Done·input/network/job count, and then recheck the console to allow general lease.
Observation/approval/start failure only stops execution before logging in, and unconfirmed cleanup blocks
general leases and leads to service failed receipt. Service termination also joins the monitor and waits
for the owner to be resolved. No permission does not allow execution before login.

The child EXE entry point connects to service bootstrap·Winlogon port·restricted mTLS runner.

## Winlogon-only desktop processing

### Lock screen with user session already prepared

In the g269 field diagnosis, even before entering the PIN, WTS reported `USER_SESSION` and a generic agent
owned the connection. When the lock curtain changed to the PIN screen,
`fault_source_pointer_snapshot_failed` and `lifecycle_desktop_switch` were recorded. The presence of the
User value does not allow the active input desktop to be considered Default.

`RunInteractive` is a separate primitive that connects only to installed input-only workers certified by
service/agent. SYSTEM · UIAccess · System Integrity · Verifies active console sessions and opens only the
correct Default or Winlogon handle selected by Windows. On each input, it checks whether the existing
scope is active, and if not, restores the original thread desktop, closes the handle, and opens a new
active desktop. This thread has no window or hook. A cleanup failure blocks the worker and does not
re-execute input. Input leases and pressed journals remain owned by one worker. Key-up after desktop
switching is also processed as release of the same journal, not as a new input. The fixed desktop policy
of portable Run and login source hook is maintained.

The actual connection of g270 connects this primitive only to general input workers that have passed the
independent authentication of the installed agent/service. portable and test serve are for default use
only. If the regular agent cannot read the source cursor from the secure desktop, only connections for
which the installation backend is selected will use the receive-only hook. It does not install local
source hook·raw mouse·capture or mark it as active, but only maintains existing mTLS/inbound authorization
and remote input coming through service lease. Normal source activation is rejected in this state.
Chrome's default desktop PIN path remains the same.

In the g270 lock test, the general agent was terminated after `lifecycle_session_lock` and restarted after
approximately 48 seconds. Input lease is not ready for this section. g271 processes
SessionLock/DesktopSwitch as a connection runner cancellation instead of process termination only for
active connections for which the actual installation backend is selected. After the source hook·input
release·worker·transport·guard cleanup all returns, it waits for 250ms and prepares a new runner as the
current desktop. Even if the secure desktop is maintained, receive-only reception begins, and when
returning to default, local capture is prepared again using the same switching path.

Redundant conversion cancels only the runner being cleaned up and does not create separate workers at the
same time. Cleanup error/timeout maintains the existing FAULTED blocking and does not automatically
restart. Maintains existing process termination policy during portable/unconfirmed backend, manual
release, and update. Logoff, session release, sleep, and shutdown also continue to stop the process. The
user session admission policy of the grant/service before logging in is not changed.

g272 retrieves only the matching sequence/op response for one fully transmitted input request in the
verified SessionLock/DesktopSwitch cancellation until the original request deadline/lease expires,
whichever comes first. It does not apply to new requests, retransmissions, heartbeats, or partial
transmissions. Manual release/termination of an independent connection intent context immediately closes
the channel, and if there is no actual response or is incorrect, OUTCOME_UNKNOWN is maintained. Since the
input mutex is released after joining until the cancellation callback, a late callback does not interrupt
the next request.

The resident runner preserves the cleanup results of the IPC client and heartbeat, and blocks the next
lease open after channel cleanup fails. The entity that confirms the final recovery receipt of the SYSTEM
worker continues to be the service supervisor. Even if the remaining number of keys is 0, the result of a
mixture of cancellation and desktop cleanup failure is not changed to success. ErrCleanup blocks the next
lease admission of the service by sending a recovery failure receipt. Even if the channel is closed
multiple times, the results of the first cleanup are preserved. The detailed cause of border entry
blocking after logging in is subject to separate on-site observation and is not believed to have been
resolved with this ACK modification alone.

After the boundary candidate, g273 preserves the results of not-ready·menu·mouse capture·key
press·move/size·lookup failure·acknowledgment·actual REQUEST transmission in a fixed code. Even if the 3
second guidance in the UI disappears, it remains in the diagnosis and late observations from previous
runners are not recorded. Key types, contents, pointer coordinates, and window identifiers are not
included in this code. It does not add actions that arbitrarily ignore Windows' keypress observations or
automatically release all keys.

In the verified SessionLock/DesktopSwitch of the installed Protected Input path, g274 does not cancel the
connection runner when the local source is idle and does not own a physical input/local return, but only
re-prepare the native hook·raw mouse·capture window. The new grant is first blocked on a lock such as a
physical input, and the new owner is opened only after all threads and windows of the existing owner have
been cleaned up. Incoming, heartbeat, and input worker leases are maintained on the same connection. If
the source is active or there is a local press, cleanup and reconnection of the entire existing session is
used, and cleanup errors are not changed to idle replacement success.

On a protected desktop, the normal authority source remains receive-only. The status of the read-only
desktop is checked at 250ms intervals, and when it returns to default, the source for the same session is
prepared again. Receiver readiness is notified only once, and the readiness of the late previous owner is
blocked by generation. Only simple cursor snapshot failures are processed through the startup race, and
restore and close failures that occur together are delivered. Manual release/termination/trust
change/cleanup failure and switching of active sources maintain the existing cancellation/ACK drain
policy.

For boundary blocking, whether native-only·hook-only·native-and-hook is pressed is additionally recorded
with a fixed code. Key identifiers and input content are not exported, and this observation alone does not
automatically release keys or ignore Windows press detection. Maintaining g274's connection and returning
to local capture after switching between login/PIN are still subject to physical device confirmation.

g275 preserves failed results in the worker's permission/desktop check as NOT_APPLIED before calling the
actual input callback. After entering the callback, partial/unknown results and cleanup errors are passed
as is. With the existing timing of ACK, before-apply, after-dispatch, stage-unknown, and ACK-unconfirmed
are classified into fixed codes.

The installed interactive worker rechecks readiness at 10ms intervals for a maximum of 100ms only in the
fixed Default/Winlogon acquisition/activity check. Each time, existing lease permissions are rechecked and
existing deadlines, scope termination, permission withdrawal, and cleanup failures of the request are
respected. Other desktops, token shortages, name validation failures, and actual input failures are not
included in this wait. The input callback is executed only once and SendInput is not retransmitted. The
actual effect of maintaining connectivity during PIN conversion is confirmed through field testing after
both updates.

g276 immediately wakes up the receive-only standby with a verified desktop notification and combines the
notifications into one. After arranging the existing hook, if the default is prepared, the fixed 250ms is
re-prepared without delay. If there are no notifications or the secure desktop is maintained, the existing
250ms health check is maintained. Do not attribute the entire delay immediately after actual login to this
wait.

In the receive-only state of a general agent, the existing default cursor hiding window cannot be used.
g276 reads the coordinates from the input worker installed just before return, and after completion of
return, opens the passive cursor window of the fixed Winlogon using the one-time receipt of the same agent
kernel PID, creation time, and exact immediately preceding lease identity. Receipt admission is 1 second,
and hiding is limited to a maximum of 60 seconds, or the earlier of the original lease expiration. The
KRS1 envelope is distinct from the KRL1 input lease and cannot be passed to the InputPort/input decoder.

If the coordinates change or there is direct input from B, it is not hidden. A separate native owner's
pass-through hook retrieves the hidden window before passing the first local click/key to Windows and does
not leave key content, screen, or coordinates for diagnosis. New entry/exit connections are performed
after canceling and joining the previous channel open. The service does not grant the next lease before
receiving the previous child's window/hook/desktop cleanup receipt, and ErrCleanup is saved as a recovery
failure. It also ends hiding the login screen, revoking permissions, terminating the agent, and timeout.
Foreground, global cursor resource·ShowCursor count, PIN input contents are not changed or collected.
Actual hiding of the cursor, restoration of direct input, and improvement of delay immediately after
logging in are subject to field testing.

g277 does not wait for the endpoint while holding the input admission mutex by omitting the optional
preparation hint while the passive owner is using the service endpoint. Actual entry is approved after
joining the existing passive open/close. If the input channel close fails, the return receipt is also
discarded and the return cannot be used with hiding permission.

Since LockApp on the lock screen may appear on the Default desktop, only the cursor display is sent
separately to the service-owned path. LockApp classification does not change the existing input
capture/acceptance policy. The passive owner of the service only connects to one of the actual active
Default/Winlogon once and does not create a window or hook and then follow it to another desktop. Token,
channel, return receipt verification and native cleanup error handling remain the same. The general
agent's cursor snapshot·show·hide records only fixed results and time buckets. Protected cursor ready is a
ready response from the secondary owner and is not an observable value of actual screen hiding.

In g278, the passive cursor owner does not consume prepared input children. The service maintains one
input child that has not yet been approved and only one passive owner, and the next input lease verifies
the session, lifetime, and token of the existing child again after receiving the cursor cleanup result.
The staging life is not extended, and expiration and cleanup failure follow existing rejection rules.
`installed_input_handoff_timing_<admission|cursor_open|cursor_retire>_<bucket>` is the monotonic elapsed
time within the process for each attempt. Because admission includes cursor_retire, the two values are
not added together. Only the fixed results and bucket are saved and the input, PIN, path, and coordinates
are not recorded. This record remains even after the detailed profile collection window.

Protection cursor preparation leaves the service launch·child connect·bootstrap, worker
verification·authentication·desktop/window preparation time of the existing KRD startup response as a
fixed bucket. This is the elapsed time of each parent and child, and the child time is included in the
bootstrap, so it is not added up. If a cursor request that is still being prepared is canceled due to fast
reentry, it is classified as canceled. Failures/timeouts while the current request is alive maintain the
existing failed record.

g279 does not create the next input child before reading the request type from service accept. Only after
passing the protected cursor preparation response, prepare the next input child separately. After the
passive owner ends, the service joins this preparation work, and child ownership is transferred only once.
Service cancellation·5 seconds preparation deadline·native cleanup failure is checked, and cleanup
uncertainty prevents the next input from being accepted. The existing 2 second unbound lifetime, session,
and token verification are maintained. This means that cursor preparation and input preparation have been
completed, and waiting for fast re-entry during input preparation is separately confirmed through physical
device diagnosis.

`inputdesktop.RunWinlogon` only opens fixed Winlogon targets separately selected by the authenticated
service-child. The default name verification of the existing `Run` is maintained. Even if a general
process passes a callback claiming authority, the scope is not opened unless it is an actual
SYSTEM·UIAccess·System Integrity·Active physical console token. Thread
impersonation·restricted·AppContainer tokens are also rejected. This test does not change the
token·DACL·policy.

Verify the fixed name of the owning handle and whether it actually receives input (UOI_IO) and connect to
the dedicated OS thread. Do not replace it with another desktop or inactive handle. After the callback
ends, the original borrowed desktop is restored and only the owned handle is closed. Entry of an incorrect
thread, scope cancellation, desktop deactivation, and restoration failure are rejected according to the
existing scope rules. This API itself does not give input permission, and service authentication, peer
lease verification, and cleanup verification must be combined with runtime. I haven't tested the actual
Windows login screen input yet.

## Winlogon input serialization and recovery

As for `inputworker.RunLoginInput`, an authenticated child opens `RunWinlogon` and provides an input port
for restricted connection callbacks. The callback is executed in a separate goroutine, and all
key/button·move·wheel·cursor inquiry, placement, and readback requests are executed in order in the same
desktop-owned thread through an unbuffered mailbox. Immediately before the execution of each request,
scope cancellation, thread, and active desktop checks are performed. Cancellation before delivery is
NOT_APPLIED, and cancellation after delivery waits for the actual result. If the result disappears due to
a panic during execution, it is OUTCOME_UNKNOWN and is not changed to a retryable failure.

A separate pressed journal preserves only presses whose actual success or application has not yet been
confirmed. Known NOT_APPLIED presses are removed from the journal and unowned releases do not send native
input. After connection cancellation, new press·move·cursor operations are blocked, but an independent
cleanup context is allowed for the owned key/button release. Even when callback ends, panic, or goexit, it
joins the callback and performs release recovery for up to 2 seconds in the same Winlogon scope. The
remaining input of the deactivated desktop is left as ErrRecovery and Remaining and is not bypassed by
default or displayed as clean handoff. Scope closing failures and callback failures are also preserved in
the final result.

`wininput.NewLoginSourceHook` is a separate fixed Winlogon mode. Bind each start observation thread and
low-level hook·raw mouse·wheel capture thread to the Winlogon scope before creating a window/hook.
Re-check the current thread/desktop for key/mouse callback, raw packet, wheel transmission, and capture
activation. If it is a different desktop, delivery is stopped. When cleaning up inactive captures after
logging in, only the owned window, touchpad registration, and correct thread attach are retrieved, and the
previous foreground window is not reactivated. Before logging in, do not start the user shell fullscreen
COM broker. Even after native cleanup and desktop restoration, an additional OS-thread lock is maintained
so that capture goroutine termination discards the corresponding OS thread. The previous Win32 message
queue is not reused for the next capture, and the thread disposal policy of a general source hook is the
same.

Starting from g269, when returning to the destination boundary, the preparation coordinates for cursor
hiding are also read from the native owner message queue of the shield window. Since regular peer workers
are not connected to Winlogon, they do not use GetCursorPos from that thread. The inquiry wait is limited
to 20ms and the request ID·local input generation·active desktop is checked. Late responses, local input,
and new entries unhide old ones. The global cursor·ShowCursor count and foreground do not change.

If the login child fails to terminate, only a limited number of types are delivered to the service in the
authenticated fixed control pipe. desktop·policy·input·capture·connection·cleanup·unknown are all failure
receipts and are not promoted to clean retirement. After the service receives the actual result of Stop,
it leaves the worker stage and reason of LOGIN-RUNTIME.json. A separate reason is also preserved for
launch·pipe·bootstrap·activation failure to start. If a numeric native error is not secured, known=false
is maintained and screen, input, window name, and user information are not recorded.

The input port and hook are bound to the authenticated child runner and service owner.

## Distinguish between normal cancellation and cleanup failure

If the canceled session is LOCAL, forwarding, worker join, native owner cleanup, and emptying of the
pressed ledger are all confirmed, and there is no deadline exceeded or ErrRecoveryUnverified, the cause of
the session's connection termination is treated as a normal cancellation. Afterwards, the supervisor's
connection/source close error, Winlogon journal remaining input, desktop restoration error, and parent job
recovery failure continue to be preserved. The simple errors.Is(Canceled) check is not used as it can hide
joined cleanup failures. Service StopPending also does not prevent existing pipes from receiving Stop, and
does not allow operations that grant new input or new permissions.

## Deployment and physical device acceptance criteria

### G280: Capturing input during lockout of logged in account

An account that has already logged in is USER_SESSION even during lockout, and no additional connection
owners are started before login. Normal resident connections continue to own mTLS, peer acknowledgment,
and lease negotiations. In the default LockApp or Winlogon, an authenticated source-only child captures
the local device and passes it to the existing resident SourceSession.

The service serially owns one fixed Source.v1 endpoint. The input endpoint rejects KRC1, and the source
endpoint rejects general input/presentation/preparation. Maintain existing actual PID·generation
time·image pin·SCM·console session·SYSTEM/UIAccess verification and job ownership bootstrap. Creates a
native hook/window only in the current Default/Winlogon selected by child. When switching desktops, clear
the existing owner and select it again.

Inactive IPC only allows observation of pointer boundaries and does not carry key/button content. Active
actions are tied to a separate capture generation. Physical press checking and suppression are performed
on the child's actual desktop and replace the resident's previous desktop checking. It does not erase
physical ledgers that are already in place. Queue·Write·command ACK·heartbeat·lifetime is finite, and
channel/authority failure requires session recovery and remote pressed journal release.

The native owner termination ACK is sent after the hook, window, and sender are organized. ACK loss or
organization failure does not quietly convert to general capture. Cleanup uncertainty stops both service
endpoints. Idle replacement maintains existing connections, and active transition follows existing full
session recovery rules. Physical device A lock → B conversion·PIN·release confirmation is required after
deployment.

If the protection capture owner is ready, the return cursor shield of the same hook thread is reused. The
show command accurately references the sequence of the snapshot command and executes it only once. It is
not owned simultaneously with a separate passive worker. After replacement, cancellation, or restore, the
previous snapshot cannot be used. If this route does not exist, the existing passive worker fallback is
maintained. The timing is snapshot/show/restore RPC round trip, and queued means that a show was requested
in the native window. It is not interpreted as the time when the actual cursor disappears from the screen.
Explicit cursor rejection does not terminate the capture connection.

Includes runtime and fixed child entry points in g262. UI/User agent uses the existing automatic startup
path after login. Do not open the GUI·Management API before logging in. Both allowing autostart in user
settings and recording administrator approval are required. After checking the existing connection on both
sides and applying the latest Protected Input installation, run `krasis-install --prepare-login PEER` as
the administrator with the current partner alias of each PC and approve it. The release is
`--disable-login` and maintains the existing expiration/revocation rules of the setting.

Reboot both sides, reboot only one side, enter the actual LogonUI, check general agent handoff after
logging in, logout, lock, user switching, network delay, and grant expiration/revocation on the physical
device. Currently, the code/mock failure path verification has been completed, but the actual boot input
test has not yet been performed. The actual installation services, authorization, certification materials
and running connections are not changed in this implementation.
