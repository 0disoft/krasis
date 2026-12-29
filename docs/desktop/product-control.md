# Device connection management GUI, phase 1

## Automatic start/recovery inquiry status

`startup_query_failed` and `recovery_query_failed` in the configuration snapshot mean that the operating
system registration status was not read. Distinguish it from `startup_failed` and `recovery_failed`, which
are confirmed to have no registration or are different from the saved settings. In case of search failure,
general settings confirmation information is displayed and it is not determined as registration failure or
normal registration. Separately read user settings are maintained as `preferencesKnown`, so lookup errors
do not arbitrarily turn off automatic update settings or change them to default values. Restoration of
unconfirmed settings will continue to be displayed as `rollback_failed`, and the registration will not be
rewritten just by inquiry.

The configuration schema and status code are managed by `internal/appsettings/status-contract.json`. JS
reads this list directly, and Go uses constants created from the same list. After modifying the list, run
`go generate ./internal/appsettings` from the repository root. `npm --prefix frontend test` fails if the
created file is different from the list and does not automatically fix it.

## App icon

The K monogram selected by the user is used in the Windows x64 executable file 3 and the management
window, taskbar, and tray. The original, ICO of size 9, and Go link resources are managed according to the
description of `assets/windows/`. In the ZIP build, check that the icon resource of each executable file
matches the ICO byte-by-byte. The UI loads large and small icons separately and releases only the handles
it owns when exiting. Development builds without resources fall back to the Windows default icon. The old
GUI is not automatically replaced, so exit from the tray and run the new build. Changing the icon does not
change input control, pairing, protocol, or agent generation.

## Show version

At the top, 8 before the actual build SHA of the management app and the generation/build SHA of the
running agent are displayed, respectively. Do not create official release versions arbitrarily. Builds
without Git information are classified as `Development build`, and modified work trees are classified as
`(modified)`. Agent information is searched for up to 0.5 seconds after task completion in the
authenticated runtime API, and in case of failure, it is displayed as `Cannot verify`. It does not reuse
versions of previous agents and does not prevent disconnection due to lookup failure.

## Management app duplicate execution and log information

The management app secures the GUI lifetime mutex within the Windows session before opening the log or
preparing the agent. If you run it again, the existing `KrasisProductControlWindow`, including hidden
windows, will be restored and the new process will be terminated. The window creation wait for the first
process is up to 3 seconds, and if a window is not found within that time, a duplicate window is not
created. If the existing process terminates first, it can regain ownership within the remaining time and
start normally.

Window restoration is requested to `ShowWindowAsync`, and full conversion is attempted as best as possible
in accordance with Windows policy. The newly launched process does not change agent connection, pairing,
PIN, or deployment. The new GUI also sends a window opening message without payload and performs
restoration and activation in the UI thread. Full switching authority is given only to the process ID of
the window and is not granted to all processes. GUI The mutexes of lifetime, startup preparation and log
recording are separate.

It detects older versions of Windows, but does not force them to quit or replace them with new binaries.
When updating, close the existing management app with `Keep connection and exit app` in the tray and then
run the new ZIP. If there are already several old version management apps running, you must close each one
the first time. The X in the window just hides it in the tray. Since only the GUI has been modified, agent
generation and peer protocol do not change.

Log warnings indicate the status of the management app and are not conclusive of agent log failures. It
displays log ownership conflicts, file open failures, save failures/queue missing during execution, and no
warnings are displayed in normal conditions. It does not display raw error strings or private paths.

Windows API Rationale:
[window asynchronous restore](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-showwindowasync),
[Front transition limit](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setforegroundwindow).

## Disconnect from one side

In an authenticated connection starting from agent generation 11, if you press `Disconnect` on one side,
the peer also stops reconnecting and returns to `LOCAL` after organizing the input. Both PCs must be
updated together. Pairing is maintained. Automatic reconnection is maintained in the event of a network
failure or abnormal process termination. If the connection has already been lost and a release signal
cannot be transmitted, the peer may also need to release it. `peer_disconnect_requested` in the diagnosis
indicates receipt of explicit release from the peer, and `disconnect_notification_failed` is failure to
transmit release notification. Input cleanup failures are left separately. The detailed contract follows
[ADR 0038](../adr/0038-explicit-product-disconnect.md).

`krasis-control.exe` prepares a product resident agent and uses a certified loopback API. It is separate
from the existing Phase 0 launcher and reuses saved product trust and connection settings.

- Provides a list of non-revoked peers with unique aliases, status refresh, connection, and
  disconnection.
- Only `LOCAL` requests a connection from the selected peer. Request success is not assumed to be
  `CONNECTED`.
- Disconnection does not depend on a successful trust list lookup. The final authority/activation status
  decision is owned by the agent.
- `Remove device` goes through a confirmation window with the default selection being Cancel. The verified
  fingerprint must also be in the current list and is only requested from LOCAL. If the alias is changed
  to another device with the same alias, cancel. Only revokes the local trust and does not delete the
  storage, credentials, or logs of the other PC. To use again, re-register.
- The start preparation and API tasks are executed outside the UI message loop with a context of up to 20
  seconds. Only one request is processed at a time.
- The current endpoint credential is reread for each new request. The error text, path, token, and
  certificate are not displayed.
- Closing the window only hides the management window when tray registration is successful. agent/session
  is maintained.
- Provides initial pairing and search for devices waiting for registration based on PIN. Automatic
  rediscovery and reconnection of general devices and free multi-screen layout editing are separate areas.

`krasis.exe` provides the same PIN registration/search, left/right placement, and re-entry settings in the
native Workspace. The PIN and search address are owned by Go, and the renderer only receives the status
code, 6 digits PIN, and opaque candidate ID. After completing PIN registration, try connecting with the
saved alias. Updates to the other device are also sent from Workspace.

## Place one computer above the other

On Windows and GNOME Wayland with one active display on each device, disconnect input sharing and open **Settings → Screen arrangement** on both g594 apps. Select the other device, then choose **Above** on one app and **Below** on the other. Reconnect from either app once the choices match. There is no environment variable, restart, or new PIN.

For **Shared edge segment (Preview)** in g596, choose where the peer sits, then set both screens' start and end percentages while disconnected. For example, with a laptop on the left, use 20–80% for the local edge and 5–95% for the remote edge. On the other device choose the opposite side and swap the two ranges. If Krasis has recently verified the peer’s saved segment, it offers to set the matching position on this device when the positions disagree. Once the positions match, **Load peer segment** fills the two ranges and **Save segment** applies them. The monitor cards highlight the saved segment. Reconnect using the existing pairing.

The preview keeps the outer 2% on each side available to the desktop and requires a span of at least five percentage points. A mismatched or older peer cannot open a partial-edge input session. Use the full-edge option on both devices to roll back without changing placement, connection address, or pairing. Windows and GNOME Wayland with one active display per device are the preview scope. Mixed scale and compositor behavior must be checked on the intended devices before treating the preview as validated there.


The setting is local to the selected paired device. The placement notice uses the latest authenticated observation and never grants input authority. The authenticated input session verifies the complementary choices itself. Ubuntu portal approval, input lease rules, and hot corners still apply. Moving the pointer to the complementary edge returns input to its source.

To return to side-by-side use, disconnect and select **Left** and **Right** again on the two devices. App placement files are separate from the legacy horizontal profile. Upgrading preserves the horizontal profile and does not enable an old g593 preview selection. Older apps still use the legacy profile.

## Change left and right placement of two PCs

Disconnect, select the other device from the list, and press `Peer on the left` or `Peer on the right`.
Only the border that goes from this PC to the other screen is saved, and the IP address, port, and trust
authority are not changed. Select the opposite direction on the other PC and reconnect. The settings are
applied from the next connection, and it is not a function to remotely change partner settings or
automatically detect physical location.

Devices without saved connection settings must first be registered with a PIN. If the address is damaged
or the device identifier is changed, storage is refused. During an active connection, the agent rejects
changes. This function is supported starting from AgentGeneration 5, and when refreshing, the previous
agent is replaced only in the idle state. Starting with g200, lookup failure, wrong direction, re-entry
distance, and storage refusal will maintain the last normal configuration of the same device and display
an error. The value of a device that has not yet been confirmed is displayed as `—`, and batch changes are
prevented until normal inquiry or unset confirmation.

## Boundary re-entry margin

Disconnect, select a partner, and press one of `Rearm at 32 px (default)`, `Rearm at 64 px`, or
`Rearm at 128 px`. After switching, you must move this distance inward from the boundary to switch again.
Larger values can immediately reduce round trips, but require more trips to reconvert. It is based on
physical pixels and is not a value that guarantees latency or usability in a high magnification
environment. It is saved individually on each PC and the same values are applied to the local exit and
return boundaries from the next connection. Address, left and right direction, and trust authority are
maintained.

The existing settings are read as 32px. An optional `rearmDistance` is added to the save format, so use
Generation 6 or higher after saving new settings. The previous agent/CLI may reject unknown fields, so
replace the executable files in the ZIP together. The entire `connection set` of the CLI is initialized to
the default reentrant value. Re-entry values larger than the screen width are rejected during the
connection preparation phase and are not automatically changed to smaller values.

## Manage from Tray

If you press the close button on the window, it will remain in the tray. During task/PIN registration, you
are instructed to close after completing or canceling. Selecting the tray icon will reopen the window, and
you can select `Disconnect` or `Keep connection and exit app` from the menu on the right. Exiting the
management app does not turn off the agent or disconnect it. Connection suspension is performed separately
with `Disconnect`. Upon termination, active PIN registrations are requested to be cancelled.

The tooltip displays the status of the authenticated agent response as a fixed phrase, and does not assume
status inquiry failure as a successful connection or local return. While the tray menu is open, periodic
inquiry pauses for a moment, and after selecting the menu, the current busy/closing status is checked
again. Re-register the icon in the `TaskbarCreated` message in the explorer. When tray
registration/version setting/update fails, a window is displayed and is not hidden without an icon. If
there is no tray, Close uses the existing management app exit behavior. Automatic startup registration is
not performed.

Win32 structure and version settings follow
[Microsoft Shell_NotifyIconW Documentation](https://learn.microsoft.com/en-us/windows/win32/api/shellapi/nf-shellapi-shell_notifyiconw).
Actual explorer restart, tray keyboard operation, and high magnification screen are subject to manual
verification.

## Agent auto-preparation

Prepare the agent when double-clicking, refreshing button, or connection request. If not, run
`krasis-agent.exe` in the same folder as the executable once without a console and wait for preparation to
complete. It does not search for executable files in the current working folder or PATH. Before execution,
check the GUI·agent hash of SHA256SUMS.txt. Hashes only detect corruption or file mixing and are not a
replacement for distributor authentication or code signing.

Compatible same/higher generations are reused. The existing v1 agent without runtime API is also reused
and is not forcefully terminated. If the lifecycle support agent is lower than the required generation,
idle-only termination is requested by specifying an instance nonce. The agent terminates after confirming
the absence of connection/pairing within the lock, and the GUI executes a new agent after the existing
agent ownership lock is released. Active sessions must be disconnected first. Protocol mismatches,
authentication errors, and bundle corruption are not bypassed by automatic termination or credential
deletion.

Simultaneous starts are serialized as separately named mutexes. Periodic state updates do not start the
agent, so there is no infinite restart after explicit termination. The agent remains even if the window is
closed. Internet updates, startup program/service registration, and firewall changes are not performed.
AgentGeneration is a local distribution generation intentionally raised when compatible products are
changed and is distinguished from Git build revision.

## Auto log

Record start/stop, preparation failure, connection start/failure, and state transition in `agent.jsonl`
and `control.jsonl` of `%LOCALAPPDATA%\Krasis\diagnostics`. Each file writes up to 256KiB and leaves only
one previous file (`*.previous.jsonl`), so the total is less than 1MiB during normal operation. There is
no internet transfer. Only fixed event code, UTC time, PID, verified build SHA/buildDirty,
run/connection/sequence/elapsed and verified boundary/injection/retry/runtime summary are accepted. PID
and free strings (error text, key input, mouse movement path, alias, IP, token, device key, raw input,
window title, desktop name, and unverified build string) are excluded. Neither raw stderr nor memory dumps
are collected. Records are processed in bounded queues so that there is no waiting for disk on the input
path. Queue overflow and write failure are notified by GUI warning or `log_incomplete` counter in agent
diagnostics. Normal shutdown drains up to 2 seconds, and queue items just before forced shutdown or power
off may be lost. File recording cannot be guaranteed due to storage permission errors or disk failure. A
second concurrent GUI may display a log ownership warning.

AgentGeneration Supports agent log registration from 2 and PIN registration from 3. Lower generations are
automatically replaced when idle. If an older agent without a runtime API is reused, only the control log
is newly recorded.

## Export diagnostics

Pressing `Export diagnostics` saves recent event records in
`%LOCALAPPDATA%\Krasis\diagnostics\support-latest.json`. You can copy by selecting the path below. Each
time you export, only the previous diagnostic file is replaced, so if you need past data, store it
separately first. Automatic upload is not performed. Only four designated logs are read, up to 256 KiB per
file, and only the allowed event codes, normalized UTC time, verified build SHA/buildDirty,
run/connection/sequence/elapsed, and verified boundary/injection/retry/runtime summaries are
reconstructed. PID and free strings (PIN, alias, IP, unverified build string, key, token, text error, raw
input, window title, desktop name) are not exported. identity/trust/control folder and other files are not
collected.

AgentGeneration 7 records the `boundary_summary` event at the start of connection execution and normal
return. The `boundary` field is optional in `krasis.support/v1`, and the previous event format is
maintained. `left/top/width/height` is the screen value used to set the actual boundary.
`physical_width/physical_height` is the physical pixel size of the current primary display (0 if query
fails), and `dpi_awareness` is the recognition value of process DPI (-1 query not possible, 0 not
recognized, 1 system, 2 per monitor). It is not a direct measurement of the magnification percentage or
the state of the DPI hook thread. `edge/gap/rearm` is the applied boundary setting. `candidates` is the
cumulative number of boundary candidate judgments and is not the number of successful control transfers.
`last_offset` is the value obtained by subtracting the X at the end of the screen from the last candidate
X, and if there is no candidate, it is 0. General movement coordinates, Y coordinates, and key inputs are
not saved. During the connection, only the starting summary can exist, so after reproducing, disconnect
and export. `complete: true` means that it is a tally of the connection execution return time and does not
mean success or error resolution. In case of forced termination, there may be no final tally. This
diagnosis does not change DPI settings or boundary operations.

Starting with AgentGeneration 8, the input agent and crash guard initialize DPI recognition for each
monitor immediately after startup. The Windows coordinates of border detection, cursor entry, and return
are set based on physical pixels, and the display scale of the management GUI does not change. If v2 is
not possible, v1 is used for each monitor, and if both cannot be set and confirmed, agent startup is
stopped. There is no fixed correction to multiply the width by 1.25. For the new diagnosis in the
125%/1920×1080 environment, the expected values are `width:1920`, `height:1080`, and `dpi_awareness:2`.
After disconnecting both sides, running the new management app will replace the previous generation agent.
In fact, screen end transition and return must be checked separately on both PCs.

AgentGeneration 9 leaves a fixed `reconnect_*` cause event for each retry standby entry.
`reconnect_acquire_failed` is a connection acquisition failure and is distinguished from a disconnection
during active control. cursor-present/restore/release stage errors are preserved and merged into worker
termination errors, and when `Destroy` fails, window and registry registrations are maintained, so they
are not promoted to recovery confirmation. `ShowCursor`/`ClipCursor` is not used and the cursor is
expressed only in the auxiliary window. In later versions of connection acquisition diagnostics,
`network_refused`, `network_unreachable`, `network_reset`, and `network_timeout` only show error type TCP.
AP Environmental causes such as isolation, firewall, or route change cannot be known without additional
evidence. `reconnect_remote_eof` means that the peer closed the stream, and is not evidence that the peer
ended it normally. `reconnect_read_io_failure`, `reconnect_*_write_failed`, and
`reconnect_*_dispatch_failed` distinguish between read, write, and message processing failures.
capture/focus related code is a failure of the input capture/focus stage. capture `setError` permanently
stops suppression immediately to `session.Abort`, and does not promote normal inactive input. Do not reuse
until source cleanup is confirmed. `heartbeat_timeout_observed` independently indicates that the return
error includes a heartbeat expiration. This indication remains even if another grooming error is selected
as the primary cause code and does not determine whether the cause is network or scheduling. Unknown
reasons are recorded as `reconnect_session_unknown`. The local connection disconnection request is left as
`disconnect_requested`. Since the clocks of the two PCs may be different, first compare the order of
events within each device. Errors in the original text, addresses, and key inputs are not collected. This
diagnostic addition does not change the heartbeat cycle, expiration limit, or retry policy.

AgentGeneration 10 safely discards the heartbeat of the same retired session that arrived late immediately
after returning to normal in the product reception loop (ADR 0020). The previous receive loop could have
turned a normal return into a reconnect by first returning an error indicating that there was no active
liveness. It maintains checking for expiration of active leases, rejects other sessions, and releases held
input, but does not change the timeout value. Since the tally of heartbeat reception observers also
includes successfully discarded frames, the reception count is not interpreted as the number of liveness
updates. This fix does not resolve the cause of capture failure or lock delay.

It can be used offline as it is saved without turning on the agent or changing the connection. Missing
logs, damaged or overly large records, or the last line during writing are displayed as
`incomplete: true`. This data is an event history and is not a current connection status or a complete
crash report. Recording times can reveal usage patterns, so check content before sharing. Disable export
during PIN registration. If saving fails, the existing diagnostic file is maintained and a guide to
confirm storage space and folder permissions is displayed. `runtime_summary` is recorded at period 5
seconds and at the end. It contains heap size, aggregation section quota, GC pause and runnable delay
upper limit bucket, working set and aggregation section CPU time, timer late, hook call/raw input
progress, reception wait, and time elapsed after start of frame processing, and processing type/maximum
time. AllocatedBytes and CPUMicros are the previous/current sample difference, not the cumulative total.
Because the entire callback time includes the external `CallNextHookEx` chain, observations alone do not
determine that a specific product is the cause. Raw input, window title, and desktop name are not
collected. Counters are atomic hot passes and worker aggregates, and approximate observations are not a
substitute for lease verification. Old idle reads are not disconnections. When notifying `desktop_switch`,
the existing process owner is canceled, so a new lease is required, and the actual conversion to UAC and
verification of the two PC were not performed. If the screen coordinates change, the existing session is
permanently invalidated, source boundary/activation and inbound prepare/commit are re-verified, pending is
rolled back, and rebuilt only in the new runner. The actual DPI/monitor conversion test was not performed.
`FrameReadBytes`, `LastReadByteAgeMicros`, and `ReadByteObserved` only indicate the progress of bytes
decrypted in TLS and delivered to the frame reader. It is a hint to distinguish between the processing
status of frames being received and frames already received, and does not directly measure TCP
retransmission/RTT or the peer's transmission status. `InjectionAgeMicros`, `InjectionMaxMicros`, and
`Injections` indicate the elapsed time during the input adapter call and the maximum/completion count
within the section. It can be compared with the reception/dispatch time, but it does not specify the input
content or cause and does not mean that slow injection has been automatically recovered. General support
export is best-effort. It only observes up to 6 seconds, there are 1 concurrent export workers, and late
results do not change the lifecycle state. Save failures or delays will remain as `diagnostic_failed`
instructions, but will not prevent Startup.Ensure or normal reacquire. It still blocks state saving and
guard failures that are essential for input safety. Temporary files are synchronized and then replaced,
but saving completion is not guaranteed when the power is turned off.

If there is a connection problem, first return to the local state with `Disconnect` and then press
`Refresh`. If the other person is not searched, check the PIN validity time and Wi-Fi/firewall of the
other PC. If it continues to fail, the diagnostic file and the status displayed on the screen are sent
together. Do not share device keys or control folders.

## Register a new device with PIN

Press `Create PIN` on the left PC and `Find nearby devices` on the right PC, select a partner, and enter
the 6 digit PIN. Registration as instructed above the button includes allowing control of both keyboard
and mouse. After completing registration, save the connection settings (invited PC is LEFT equipment/exit
RIGHT, participating PC is RIGHT equipment/exit LEFT, input port 45872) and the GUI requests a connection.
It is not a function that detects physical location. Existing trust and pairings are not deleted, and
existing devices do not need to be re-enrolled.

The search uses only the UDP 45873 responses that the invited PC opens for 2 minutes. The findings are not
to be relied upon and the PIN is not advertised. Registration does not quietly switch to the existing SAS
pairing using the dedicated TLS ALPN `krasis-pin/1` of TCP 45871. Firewall permissions follow the OS
policy and the app does not change the rules. It may not be found in AP isolation·VPN·multiple NIC
environments. OS Network permissions or firewall approval must be granted by the user. Advertisements and
tasks are terminated when registration is canceled or completed/failed/expired.

The PIN is a random 6 digit, one-time use, up to 2 minutes, if failed, it is discarded and a new
invitation can be created after 30 seconds. PAKE uses the P-256 implementation of
[schollz/pake v3](https://github.com/schollz/pake). Two-way key confirmation binds to the TLS exporter and
invitation ID and rejects proofs relayed to other TLS connections. The entered PIN, original text error,
and PAKE keys are not saved in the log file. This is a development test build and does not claim to have
been independently audited for password security. In case of queue/forced termination/distributed save
failure, check both results.

## Verification boundary

Projection and request testing, Windows GUI compilation, and ZIP configuration verification are
automatically verified. GUI Actual clicks, fonts, and high-magnification screen layout are subject to
manual confirmation. Automated testing does not run a GUI or input agent. It does not add any new input
paths or trust storage formats.

For the existing CLI bundle, users reported normal operation of A↔B pointer switching, keyboard input, and
disconnection. This is a basic manual verification of the two devices and does not replace GUI
verification or lock/sleep/admin app verification.

## Wayland edge transfer during peer startup

If the peer has not granted a transfer within two seconds, Krasis pauses
the compositor capture and returns input locally. A late grant cannot move
the pointer to the peer. With a confirmed pause, no held input and the
same pending request, the agent allows up to two seconds for rejection
or abort to complete. Once local ownership is restored, capture can
restart on the existing connection. Move to the edge again to retry.
Missing confirmation, held input or an unresolved request still requires
session recovery. This does not extend the compositor grab or lease deadline.
