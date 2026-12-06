# Device probe runbook

- Status: Experimental
- Scope: `H-A`, `H-B`, `S-A`, `S-B`
- Execution method: User manual execution only

## Assumptions

Prepare the `krasis-probe-kit-windows-amd64-<commit>.zip` artifact from GitHub Actions or the locally
verified `krasis-probe-kit-v21-queue-disposition-r2-windows-amd64.zip` once and use the same ZIP in both
places. The v21 r2 local package creates only the configured intent
`krasis_probe_kit_package_v21_queue_disposition_r2`. This artifact is not a signed release or installer.
Windows may display a provenance warning and will not run copies for which the commit and checksum cannot
be verified. Do not mix files of different versions or revisions in a pair.

There is no need to turn on all four devices at the same time. You can run `H-A` and `H-B` at home and
`S-A` and `S-B` at the study cafe on different days. On each device, it saves important work in other
programs and temporarily turns off programs that automatically operate the mouse or keyboard.

## Integrity Verification

Immediately after unzipping to a new directory, check SHA-256 of the entire executable file, helper,
runbook, and build metadata. The verifier also rejects additional files or subdirectories that are not in
the manifest. The PowerShell below is for manual human verification and does not grant agent command
authority.

```powershell
.\verify-kit.ps1
```

If `Probe kit checksums verified.` does not appear, it will not be executed. This test looks for partial
tampering and damage after downloading, but is not a signature that prevents cases where the artifact and
`SHA256SUMS.txt` were replaced together. Also check the GitHub workflow run, commit, and artifact sources.
`phase0-check` only compares the clean build revision in the report and does not recalculate this kit
checksum. Therefore, if you lose the records of the workflow run and kit SHA-256 used on the four devices,
you will not insist on using the same artifact with just a checker pass.

## Run with button UI

The verified kit includes `krasis-launcher.exe` with manual CLI. If you run the launcher from the same
directory where you unzipped it, you can use the button instead of the long `agent-session` command. If
Windows blocks execution, it rechecks the checksum and artifact source and does not automatically bypass
the warning to ignore it. The launcher also checks SHA-256 in the entire distribution file when starting,
and blocks the pair and connection if there is a mismatch. Therefore, there is no need for a separate
PowerShell checksum command in the button path. It does not replace code signing and GitHub artifact
origin verification.

1. In HP15, keep the role `HP15 · Listener`, the alias `S-A`, the default role corresponding to edge, and
   check the current HP15 LAN IP port and execution time.
2. Clicking `Create new pair` automatically sets the new listener credential and opens the `connector`
   directory to copy. `secrets` Even if there is no parent, the launcher creates a protected directory
   first. Copy only the opened `connector` directory to `secrets\connector` under the kit of gram13. Do
   not copy the entire pair or listener private key.
3. In gram13, set the role to `gram13 · Connector`, the alias to `S-B`, the same HP15 IP and port, and
   press `Prepare connector`.
4. First press `Start connection` on HP15 and then on gram13. Closing the `Safe stop` or launcher window
   requests agent cleanup, not process kill.
5. When the run is finished, press `Copy report` once on each laptop to deliver only the agent+guard JSON
   for this run. When you restart the launcher, it does not automatically select the previous run, so
   check it directly with `Open folder`.

This UI does not automate the firewall, LAN connection, credential copy, and startup sequence on both
laptops. The pair credential is for short-term experimentation, and if it has expired, has insufficient
remaining life until the end of requested execution, or has passed through another account, a new pair is
created. If there is a problem with the launcher, the manual CLI procedure below is the source of truth.

## Collection

Choose only one device alias that matches your actual location and laptop. The commands below are for
manual execution by humans.

```powershell
.\collect-probe.ps1 -DeviceAlias H-A
```

The capture interval of the basic `Basic` mode is 30 seconds. When guidance appears, use the pointer,
wheel, basic mouse button, and keyboard for each section. The script creates a new JSON containing the UTC
timestamp under the `reports` directory and does not overwrite the existing report.

To immediately check omissions by input type, use `Guided` mode. The three steps keyboard, pointer, and
wheel/buttons each run for a default 10 seconds.

```powershell
.\collect-probe.ps1 -DeviceAlias H-A -Mode Guided
```

On other devices, just change the alias. The houses are `H-A` and `H-B`, and the study cafes are `S-A` and
`S-B`. Do not reuse different aliases on the same laptop.

After collecting the `Basic` mode report, you can check the schema and comparison conditions with the
command below. This command is also for manual execution by humans.

```powershell
$reports = @(Get-ChildItem -LiteralPath .\reports -Filter '*-basic-*.json' -File | Select-Object -ExpandProperty FullName)
.\krasis-lab.exe probe-check @reports
```

If different build revisions, dirty builds, durations, or duplicate device aliases are mixed, comparison
is determined to be impossible. `Guided` report is not currently `probe-check` input, and directly checks
`passed` and `failureCodes` for each stage.

## pointer edge shadow

In equipment that has passed the Guided and Basic probes, separately check whether the current legacy hook
coordinate path loses movement outward from the edge of the screen. This step is also for manual user
execution only. Completely close Deskflow and other input sharing/automation programs, and run each device
one by one.

Example of right edge of left device:

```powershell
.\krasis-lab.exe pointer-shadow --device S-A --edge RIGHT --duration 10s --output .\reports\S-A-pointer-shadow.json
```

On the right device, change the alias to `S-B` and the edge to `LEFT`. When the capture guide appears,
move the cursor to the designated edge and then continue to move the mouse or touchpad in the direction
outside that edge. This command suppresses local input and does not send it to other devices.

Check the report's `completed=true`, `passed=true`, empty `failureCodes`, and positive numbers
`raw.outwardWhileHookAtEdge` and `signature.observed=true`. If `injected_pointer_interference` is present,
the automation program has not been completely terminated, so preserve the report and run it again with a
new output.

This report only has an aggregate count and does not store pointer coordinates or trajectories.
`passed=true` means that the legacy edge-clipping signature has been confirmed, not that production raw
input forwarding or pointer latency has passed.

## Single-equipment wheel surface diagnosis

If the two-finger scroll remains only on the source device, do not repeat the experiment on both devices,
but run it on the one problem device first. The gram13 example is as follows.

```powershell
New-Item -ItemType Directory -Path .\reports -Force
.\krasis-lab.exe wheel-surface --device S-B --duration 10s --output .\reports\S-B-wheel-surface.json
```

Move the pointer, left/right-click, and use two fingers to scroll vertical/horizontal. No network,
credentials, listener, or HP15 is needed. Quit input sharing and automation applications such as Deskflow.

`MOUSEEVENTF_MOVE|MOUSEEVENTF_MOVE_NOCOALESCE` tagged peer pointer move `+1/-1` pair is entered at the
start and end, respectively. The normal hook swallows all four `WM_MOUSEMOVE` and does not create a wheel
event, so it does not contaminate the Raw Input wheel evidence. Without a hook, the cursor can move
instantly, and even if the pair net sum is 0, it cannot be guaranteed to be completely harmless. Save
important work and run it on a blank test screen.

Since output does not overwrite the existing file, a new name with a timestamp is used when re-executing.
First, check `completed=true`, `passed=true`, empty `failureCodes`, `signature.hookHealthConfirmed=true`,
and `observation.sentinel.requested=inserted=observed=swallowed=4`. `observedPath` is interpreted as
follows.

- `HOOK_AND_RAW`: Confirms observation of only two surfaces. The aggregate count alone does not determine
  the same OS event, production owner, or duplicate prevention.
- `HOOK_ONLY`: Maintain hook-owned candidates, but continue to investigate loss of active session
  callbacks.
- `RAW_ONLY`: Measures `rawObserved` and hook health together in active session. This result alone does
  not give payload ownership to Raw Input.
- `NEITHER`: If actual scrolling was performed, separately examine the surface of Precision Touchpad
  pointer/gesture.

`passed=true` is not a wheel observation, but a collection/sentinel health and passage of non-sentinel
physical moves or button interactions. If there is actual interaction, `NEITHER` is also valid. The past
`agent-session` wheel 0 also does not prove the absence of Raw Input. At that time, the mapper did not
measure `RI_MOUSE_WHEEL` and `RI_MOUSE_HWHEEL` and ignored them. standalone `77/77` `HOOK_AND_RAW` refute
the absence of raw, but do not approve the separation of hook suppression and raw send.

## Windows 11 touchpad pointer surface diagnostics

In active `agent-session/v12`, pointer move/button is transferred, but while `hookObserved`,
`synthesizedObserved`, and `rawObserved` are all `0`, if two-finger scroll operates in the source local
window, do not run the two device sessions again, but run them on one gram13.

```powershell
New-Item -ItemType Directory -Path .\reports -Force
.\krasis-lab.exe touchpad-surface --device S-B --duration 15s --output .\reports\S-B-touchpad-surface.json
```

When the visible test window opens, place the pointer inside the window and perform vertical/horizontal
two-finger scrolling several times each for 15 seconds. Do not switch or close windows. This command takes
the foreground, so you save important work and run it in an empty test environment. Network, credential,
listener and HP15 are not required.

Check the following together:

- `completed=true`, `passed=true`, empty `failureCodes`
- `api.registerAvailable=true`, `api.pointerTypeAvailable=true`, `api.registered=true`
- `window.created=true`, `window.foregroundObserved=true`, `window.deactivations=0`
- `pointer.touchpadConfirmed>0`
- `signature.observedPath` becomes `POINTER_ONLY` or `POINTER_AND_LEGACY`

`LEGACY_ONLY` does not prove the device or cause of conversion of the legacy wheel and is not a success.
If it is `NEITHER`, check whether the gesture was actually performed and re-execute it only once with a
new output. Coordinates, pointer ID and delta should not be in the report. This result is not a production
fix, but a diagnosis for choosing the next owner's experiment.

In a new build containing production source that combines Raw Input move/button and foreground
touchpad-capable window-owned wheel, run `agent-session` below again with the same S-A/S-B pair. Just
passing the shadow report does not determine that the source modification has been completed. Check
whether the pointer moves smoothly in one direction from the destination, whether the click position after
the move is correct, whether the wheel and primary button are applied only once, and whether both sides
after return are `LOCAL`, and check the queue/session/injection failure in both reports together. 1000Hz
mouse verification records the polling rate and runs separately.

## Two equipment peer probes

There is no need to turn on all four devices at the same time. Repeat the same procedure with `H-A` and
`H-B` at home and with `S-A` and `S-B` on separate days at the study cafe.

First, create a test-specific credential bundle. `192.0.2.10` is an example for documentation purposes, so
replace it with the actual LAN IP or DNS name of the listener. The creation directory must not already
exist.

```powershell
.\krasis-lab.exe peer-credentials --output .\secrets\home-pair --server-name 192.0.2.10
```

Safely copy only `listener/` to the listener laptop and only `connector/` to the connector laptop.
`peer.pem` in each directory is the public certificate of the other role and the allowlist fingerprint
source. Do not duplicate the entire bundle and the private key of the other role on both devices. The key
is not placed in the Git, report folder, or synchronized drive, but is deleted after completing the
experiment within 24 time.

Immediately after copying, on each target laptop, lock its role directory back to the current Windows
user. The user SID of the creating PC may be different from the SID of the target laptop, and regular file
copying may loosen the ACL, so if this step is omitted, `peer-probe` and `agent-session` will refuse to
load the private key.

```powershell
.\krasis-lab.exe peer-credentials-protect --directory .\secrets\listener
```

On the connector laptop, change the path to `.\secrets\connector`. Do not use reparse points or
shared/synchronized directories. Keys that were exposed to untrusted users or locations before protection
should not be reused with this command, but should be discarded and regenerated.

On each target laptop, import your `peer.pem` once into the local trust store. Alias is a display name
that identifies the other laptop.

```powershell
.\krasis-lab.exe trust import --store .\secrets\listener\trust --peer-cert .\secrets\listener\peer.pem --alias H-B --allow-inbound-control
.\krasis-lab.exe trust list --store .\secrets\listener\trust
```

On the connector laptop, change `listener` to `connector` and the alias to `H-A`. If you cannot check the
fingerprint and role or have imported it incorrectly, do not edit the store file by hand, but
`trust revoke` the fingerprint and start over with a new credential bundle.

Run it first in the listener.

```powershell
.\krasis-lab.exe peer-probe listen --device H-A --address 0.0.0.0:24876 --ca .\secrets\listener\ca.pem --cert .\secrets\listener\identity.pem --key .\secrets\listener\identity-key.pem --output .\reports\H-A-peer.json
```

On a trusted private LAN or personal hotspot, check that the Windows firewall allows access to the actual
IP and port of the listener only to the connector address, and then run it on the connector. If you cannot
check the firewall restrictions by address on the public LAN, do not open the Phase 0 listener. The
address and server name below are examples for documentation, so replace them with the actual listener
address and certificate name.

```powershell
.\krasis-lab.exe peer-probe connect --device H-B --address 192.0.2.10:24876 --server-name 192.0.2.10 --ca .\secrets\connector\ca.pem --cert .\secrets\connector\identity.pem --key .\secrets\connector\identity-key.pem --output .\reports\H-B-peer.json
```

Both reports must be `completed=true`, `authenticated=true`, `sessionsCompleted=2`, and
`freshIdentities=true`. No address or session identifier is stored in the report.

## Actual input agent session

First, `peer-probe` only proceeds with the same device pair that passed through on both sides. Place both
laptops on the same desk within reach, close important tasks, and memorize emergency release
`Ctrl+Alt+Shift+F12` first. Do not run it when only one side is in a remote location.

listener example:

```powershell
$HeartbeatInterval = Read-Host 'heartbeat interval'
$PeerTimeout = Read-Host 'peer timeout (must be longer)'
.\krasis-lab.exe agent-session listen --device H-A --address 0.0.0.0:24876 --ca .\secrets\listener\ca.pem --cert .\secrets\listener\identity.pem --key .\secrets\listener\identity-key.pem --trust-store .\secrets\listener\trust --edge RIGHT --duration 2m --heartbeat-interval $HeartbeatInterval --peer-timeout $PeerTimeout --output .\reports\H-A-agent.json --guard-output .\reports\H-A-guard.json --allow-live-input
```

Example connector:

```powershell
$HeartbeatInterval = Read-Host 'same heartbeat interval used by the listener'
$PeerTimeout = Read-Host 'same peer timeout used by the listener'
.\krasis-lab.exe agent-session connect --device H-B --address 192.0.2.10:24876 --server-name 192.0.2.10 --ca .\secrets\connector\ca.pem --cert .\secrets\connector\identity.pem --key .\secrets\connector\identity-key.pem --trust-store .\secrets\connector\trust --edge LEFT --duration 2m --heartbeat-interval $HeartbeatInterval --peer-timeout $PeerTimeout --output .\reports\H-B-agent.json --guard-output .\reports\H-B-guard.json --allow-live-input
```

These two values are not product defaults but are experimental inputs for this evidence set. Enter the
same value again when running Home and Study Cafe and verify the match using the millisecond field in the
report. Do not accept specific numbers as product defaults prior to measurement.

During execution, use A's physical mouse to move from the right end of A to B and check the pointer,
wheel, basic buttons, and safe test key. Since the source of this outbound lease continues to be A on
screen B, it reaches the left end of B with the same A mouse and returns to A. Only after both parties
confirm that they have returned to `LOCAL`, start a separate B→A lease at the left end of B using B's
physical mouse or touchpad. Do not mix the physical input of the destination with the return operation of
the existing lease. Do not cross the boundary while pressing a key or button. If you see abnormal
behavior, stuck input, or unexpected suppression, press emergency release immediately.

In the Precision Touchpad direction, two-finger vertical scrolling is also performed on the remote screen.
Both `sourceInput.wheels` of the source report and `destinationInput.wheels` of the destination report
must increase, and it is a failure if the window below the cursor remaining at the entry border of the
local source screen scrolls instead. The general mouse wheel is also verified separately to ensure that
one notch is not applied twice due to overlapping hooks and raw inputs.

In v13, a small `24x24` capture surface may be briefly visible under the source edge cursor immediately
after the outbound grant. The touchpad wheel is passed only if this window owns the foreground. Do not
switch to another window while active, and check whether the surface disappears after return and the
previous source window focus is restored. Losing the foreground should safely end in a session failure and
the same execution will not be used as evidence of success.

If a missing wheel or session failure occurs, look at `sourcePipeline.wheel` in the source report in
order. `rawObserved` is a non-zero raw vertical/horizontal wheel axis without a valid tag in the active
source session, and `activeHookMoves` and `activeHookButtons` are physical hook move/button callbacks
without a tag in the same section. `windowObserved` is the legacy vertical/horizontal wheel received by
the active capture window. These values and the existing hook wheel counter are independent aggregates,
so they do not correlate the same OS event or require exact equality. Even if the raw counter increases,
it does not mean that the raw input owns suppression, mapping, and send. On touchpad, `hookObserved=0`,
`rawObserved=0`, and `windowObserved>0` are predictable v13 paths. In a regular mouse, you can observe the
same wheel as the hook and window, but the payload only creates a window. `mapped`, which is smaller than
the sum of observations, excludes zero·Krasis-tagged·self-test-tagged mapping, `rejectedInactive>0` means
a section where control has already returned to the local, `rejectedInvalid>0` means an action contract
error, and `rejectedOverflow>0` means bounded queue saturation. `queueAccepted>sent` is an action that
stopped before the sender. If it is `rawObserved>0` but is `sent==0`, the report should fail as
`raw_wheel_observed_without_forwarding`. If it is `windowObserved>0`, but it is `sent==0`, it must fail as
`window_wheel_observed_without_forwarding`. If there is a source action, `captureActivations>=1`,
activation and deactivation must be the same, and the sum of the focus restore results must be equal to
deactivation. If there is a failure, it must be
`focusRestoreApiRejected+focusRestoreVerificationLost=focusRestoreFailed`. The former means Windows
rejects API, and the latter means foreground verification contention immediately after API success. v20
attempts as many post-hide focus releases as there are failures, leaving exactly one of recovered,
unavailable, or capture-retained. capture-retained or focus fallback detach failure is unsafe. Raw Input
is an asynchronous queue, so move the pointer immediately after crossing the boundary or click once to
leave hook health, wait for 1 second, and then operate the wheel. Still, the same failure must occur to
rule out the possibility of backlog just before switching. Compare both `supervisor.firstFailure` and
`failureCounts` together. The count sum is equal to `sessionFailures`, and `firstFailure` must be included
in the distribution. If the peer reader wakes up after closing the connection due to the source cause,
`controlFlow.transport.localConnectionInterrupts` and `readAfterLocalInterrupt` may increase together, so
the subsequent read error is not considered the cause. Do not append raw errors or input values to the
report.

Intermittent boundary transition compares both `controlFlow`. In source, it must be
`boundary.queued=sourceInput.boundaryIntents`, `boundary.admitted=outbound.requestWriteCompleted`, and the
sum of admitted, dropped-not-ready, blocked-local-menu, blocked-local-interaction, and admission-failed
must be exactly the same as queued. blocked-local-interaction must be equal to the sum of mouse-capture,
pressed-input, and move-size subtypes. `blockedLocalMenu` and `blockedLocalInteraction` are safe blocks
that do not source foreground menu, mouse capture, pressed input, or send requests during the move/size
loop. Grant receive is classified as apply success/failure, apply success is classified as source session
activation success/failure, and source session activation success is classified as capture activation
success/failure. For successful capture, the sum of `sourcePipeline.wheel.captureActivations` and commit
write results must be equal, and for capture failure, the sum of abort write results must be equal. The
destination must be `entryPrepared<=entryPrepareAttempted`,
`inbound.commitReceived=inbound.entryCommitted=destinationInput.entries`, and
`inbound.returnArmSucceeded=destinationInput.returnArms`, with all `entryPrepareAttempted` preserved in
commit or rollback attempts. Since the aggregate is not a generational trace, it does not force counters
from different generations to be paired into one event.

After receiving control in each direction, it remains active for at least two heartbeat intervals. This
time is not the product default, but is a multiple of the interval entered directly in the execution.
Then, a receive gap sample inside the session equal to more than 2 times for each transmission and
reception remains in both reports.

Both reports are `schemaVersion=krasis.lab.agent-session/v21`, `completed=true`, `passed=true`,
`crashGuard.started=true`, `crashGuard.cleanShutdown=true`, `lifecycle.monitorStarted=true`,
`lifecycle.cleanShutdown=true`, no lifecycle event, `lifecycle.rearmRequired=false`, positive number
`heartbeatIntervalMillis`, larger `peerTimeoutMillis`, `supervisor.activeCount>=1`,
`liveness.heartbeatsSent>=2`, `liveness.heartbeatsReceived>=2`, `liveness.receiveGapSamples>=1`, and
`0<liveness.maxReceiveGapMillis<peerTimeoutMillis`. The source report must have
`sourceInput.boundaryIntents>=1` and at least one source input action, and the destination report must
have `destinationInput.entries>=1`, `destinationInput.returnArms>=1` and at least one destination input
action. For all `destinationInput.injectionFailures`, `0`, `destinationInput.cursorRollbacks.failed=0`,
and the sum of restores, non-restores, and failures of rollback must be equal to the number of attempts.
It must be the sum of `destinationPipeline.applied+retiredDrained+rejected=received`,
`destinationPipeline.applied=destinationInput` action and `rejected=0`. The sum of `controlFlow` must be
valid, and both stage failure and not-ready boundary drop must be `0`. For reports with source actions,
capture activation/deactivation total, foreground fallback outcome, and focus restore classification must
also meet the above conditions. Additionally, the sum of `sourcePipeline.queue.dequeued<=enqueued`,
`discardedStale<=dequeued`, `residenceSamples=dequeued`, and source actions must be less than
`dequeued-discardedStale` to pass the bounded peer input experiment for the pair. In addition, in the
touchpad acceptance execution, source `windowObserved`, `mapped`, `queueAccepted`, `sent` and destination
`wheels` must all be positive numbers. Even if only one direction is executed, checker evidence is
sufficient if the source and destination reports complement each other. Reverse usability is a separate
manual verification item and does not require exact source/destination count matching. The home pair and
study cafe pair may be repeated on different days.

In v21 queue/disposition acceptance, first close all menu, drag, pressed input, and move/size and make a
round trip at least 20 times. The normal foreground acquisition may be `foregroundFallbackAttempted=0`. If
a fallback was needed, attempted is equal to the sum of the five outcomes, and only the successful outcome
should lead to capture activation and commit. A failure to attach, detach, or retry must end with an abort
and destination rollback, and is a failure if an automatic retry loop occurs in the same execution. If
general focus restoration is rejected after return, `focusRestoreFallbackAttempted` increases and must be
classified as one of five outcomes. The fallback success ends with the final `focusRestored`. If fallback
fails, the post-hide outcome must be recovered or unavailable, and source hook termination, remote EOF,
reconnection, and not-ready boundary drop must not be created. Only capture-retained and detach failure
are terminals. If you feel slow motion, do not quit, but go back and forth a few more times and leave
`sourcePipeline.queue.maxDepth`, `maxResidenceMicros`, `discardedStale`,
`destinationPipeline.retiredDrained` and supervisor failure distribution in the same report. Input
coordinates or key values are not recorded in the report.

## Windows lifecycle fault injection

Restart the session using a new report path that is different from the normal pair execution, and manually
trigger Windows locks, sleep/wake-up, or display topology changes one at a time in the active state. If
the existing session is automatically restored after the event, it is a failure. The agent report must
leave `stopReason=lifecycle_transition`, corresponding `lifecycle_*` failure code,
`lifecycle.rearmRequired=true`, supervisor `STOPPED`, and crash guard normal termination. This report is
not used as a `agent-session-check` success input, but is stored separately as fault evidence. After
unlocking or returning to sleep, it is explicitly re-executed with a new output path only after confirming
that both processes have terminated.

After collecting the two reports in one directory, run the strict pair checker.

```powershell
.\krasis-lab.exe agent-session-check .\reports\H-A-agent.json .\reports\H-B-agent.json
```

Check `valid=true`, `pairPassed=true` and exit `0` together. Do not edit the report by hand and pass it.
Failure reports and emergency release reports are also stored separately for cause analysis.

The aggregate-only redacted result recording format follows
`docs/experiments/results/2026-07-16-study-pair-v13.md`. This example only passes the default touchpad
wheel pass and does not replace the external mouse, lifecycle fault, and parent kill gates.

## Destination force quit recovery

This step is performed manually by a human only if both devices are on the same desk and both
`agent-session-check` passed first. Record `agent_pid` output by the agent. In the source, press and hold
the test key in a safe window such as Notepad, and in the destination, in a separate PowerShell, force
quit **agent PID only** with the command below. This command is a manual procedure only for people who do
not have permission to run the mustflow agent. Do not terminate guard PID.

```powershell
Stop-Process -Id <agent_pid> -Force
```

Place the key in the source and immediately check if the input in the destination is normal. If a guard
report is generated, inspect it.

```powershell
.\krasis-lab.exe crash-recovery-check .\reports\H-A-recovery.json
```

In the forced shutdown experiment, when running for the first time, a new path that is different from the
existing normal shutdown report is specified, such as `--guard-output .\reports\H-A-recovery.json`. It
must be `valid=true`, `reason=PARENT_EOF`, `attempted>=1`, `released=attempted`, and `remaining=0`. Repeat
H-A and H-B once as each destination, and repeat S-A and S-B in the same manner at the study cafe on the
other day.

## Sequential Phase 0 Aggregation

Copy the files collected with the same clean build, duration, heartbeat interval, and peer timeout at home
and at the study cafe to one directory, then change the file names to `H-A-agent.json`, `H-B-agent.json`,
`S-A-agent.json`, `S-B-agent.json`, and `*-guard.json` and `*-recovery.json` for each alias. Run the
human-only helper below in the probe kit. The collection dates may be different and there is no need to
turn on all four devices at the same time.

```powershell
.\check-phase0.ps1 -ReportDirectory .\reports
```

Both `passed=true` and exit `0` must appear for the Phase 0 evidence gate in this range to pass.

## Failure handling

- exit `0`: Report generated with all steps completed
- exit `1`: Partial reports may have been created, so keep them together instead of deleting them.
- exit `2`: alias, duration or output path error
- exit `3`: Not supported on current platform

JSON should not contain raw keys, input strings, pointer coordinates, host names, or window titles.
`completed=false` is also necessary evidence for failure analysis.

## What we haven't proven yet

The basic/guided probe inspects only the hook, aggregate capture, and tagged `SendInput` of one device.
`peer-probe` only tests authenticated connections and protocol frame round trips between two laptops. The
normal termination of the crash guard in the `agent-session` report proves that the guard process and IPC
have been executed, but it does not prove recovery by forcibly stopping the parent the moment the actual
input is down. The forced shutdown, receiving the sleep/lock message, explicit rearm after cleanup, and
the actual `SendInput` release remain as separate manual experiments when both laptops are on the same
desk.
