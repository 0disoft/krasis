# Phase 0: Windows Input Safety Verification

- Status: In Progress
- Owner: cherr
- Product range based on: `docs/product/02-spec.md`
- Based on architecture: `ARCHITECTURE.md`
- Result history: This document, the redacted execution history of `docs/experiments/results/` and its
  successor ADR

## Purpose

Before creating a full Krasis, answer the following questions on the actual target laptop:

1. Can a Go process observe Windows physics input without missing or duplicating it?
2. Can local input be suppressed only as long as needed and released again on any failure?
3. Is it possible to break the loop by injecting a synthetic input corresponding to the remote input and
   passing it back?
4. Is it possible to terminate processes, disconnect, sleep and lock without leaving keys and buttons
   pressed?
5. Is a pure Go adapter sufficient, or do I need a small native module or a separate crash guard?

The output of this step is not product code, but reproducible evidence that can be used to select an input
adapter or discontinue the project.

## Scope

### Included

- Observe keyboard key down/up
- Observe mouse movement, wheel, and buttons down/up
- Distinguish between physical and synthetic inputs
- Synthetic Input Injection
- Optional local input suppression and automatic dismissal
- Left and right edge detection of a single active display
- Abnormal process termination, locking, sleep and user session changes
- Actual limitations between normal and administrator privilege windows
- Built-in touchpad and external mouse in use

### Out of scope

- peer discovery, Internet or LAN transmission
- Pairing, certificate and encryption protocol
- Wails, Svelte and tray UI
- Installer and automatic updates
- Multiple monitors, three or more, clipboard and file sharing
- Login screen and Windows Secure Desktop support
- Kernel driver development

## Confirmed and unconfirmed environments

What was confirmed by the user was that there were two Windows laptops at home and two at the study cafe.
The next value is `UNDECIDED` until the equipment is investigated.

- Windows edition, version and build
- CPU architecture
- Administrator privileges available?
- DPI and scaling
- Touchpad manufacturer and driver
- External mouse model and polling rate
- Whether Modern Standby is supported
- Vaccine or EDR
- Client isolation on public Wi-Fi

## Equipment ledger

Do not fill in guesses until the actual value is confirmed.

| ID | place | Windows/build | CPU | DPI/magnification | input device | polling rate | Standby | security products | Administrator rights |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| H-A | house | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED |
| H-B | house | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED |
| S-A | Study Cafe | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED |
| S-B | Study Cafe | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED | UNDECIDED |

## Safety premise

The input suppression experiment build will not be executed until all of the conditions below are met.

- Inhibition is activated only during short, limited experimental periods that are explicitly initiated.
- The watchdog automatically releases suppression independently of the experimental process.
- Both the experimental process termination and the exception handling path are unsuppressed.
- The emergency release operation does not depend on only one input path under test.
- An independent recovery means is provided to terminate the experimental process, such as another laptop
  or a separate input device.
- The first suppression experiment is performed on a machine free of important tasks and unsaved
  documents.
- Do not start suppression experiments on both laptops at the same time.

Implementations without a watchdog and independent recovery means are eliminated as candidates for Phase 0
even if the function is functional.

## Personal information and evidence collection principles

- The actual key value, input string, and absolute mouse coordinate trajectory are not saved in the file.
- Evidence records only the event type, physical/synthetic classification, sequence, relative time,
  processing results, and error code.
- Window titles, names of running programs, user names, and network identifiers are not collected by
  default.
- If screen recording is necessary, use only a blank desktop for testing and a document for testing.
- Before creating a support bundle, separately check that raw input is not included.

## Candidate implementation boundaries

The tentative name of the experimental CLI is `krasis-lab`. The command name is not part of the product
CLI contract and can be deleted or changed after Phase 0.

| experiment border | role |
| --- | --- |
| `capture` | Input event observation and physical/synthetic classification |
| `inject` | Limited test input injection and cleanup |
| `suppress` | Selective suppression with automatic release |
| `edge` | Observation of left and right boundary intentions |
| `recover` | Cleaning up pressed status and verifying `ReleaseAll` |
| `diagnose` | Environment and adapter capability output |
| `probe` | Combines diagnostics, bounded capture and injection selftest in one device with independent JSON proof |
| `stress-selftest` | In the same process, the hook session and tagged injection round trip are repeated during the bounded window |
| `guided-probe` | Check keyboard, pointer, and wheel/buttons as aggregate evidence at each stage |
| `probe-check` | Verification of schema and comparability of basic probe JSON for each device |
| `pointer-shadow` | Compare raw input relative packet and legacy hook edge delta loss with aggregate evidence |
| `wheel-surface` | Separate measurement of hook/raw input wheel surface and tagged pointer-move hook sentinel in one equipment |
| `touchpad-surface` | Aggregate measurement of `PT_TOUCHPAD` pointer·legacy wheel surface in Windows 11 touchpad-capable foreground window |

Each boundary must produce human-readable results and redacted machine-readable results from the same
internal result model. Specific flags and exit codes are confirmed with the CLI contract immediately
before implementation.

## Current implementation status

- `diagnose`: Completed implementation and current development host smoke
- `capture`: Implements low-level keyboard/mouse hook, aggregate counter, bounded duration and normal hook
  release
- `selftest-inject`: Transmission of tagged relative mouse move round trip, implementation of hook
  observation and cursor return verification
- `stress-selftest`: Repeated verification implementation that stops at the first clean defect while
  separating physical input interference attempts
- `probe`: Implements device alias, build identifier, diagnostics, aggregate capture and selftest to be
  saved as an irreplaceable JSON file.
- `guided-probe`: Keyboard, pointer, wheel/buttons Step-by-step missing code and aggregate snapshot
  storage implementation
- `probe-check`: unknown field, trailing JSON, size, schema, build and duration comparison verification
  implementation
- `pointer-shadow`: Implementation of lab-only characterization that simultaneously observes raw input and
  low-level hooks, but saves only edge-clipping signatures as aggregate JSON without suppression,
  injection, or network transmission.
- `wheel-surface`: Implement single device diagnosis that counts hook physical/synthesized wheel and Raw
  Input wheel flag·signed delta and checks hook health with tagged relative pointer move `+1/-1` pair of
  start and end
- `touchpad-surface`: Implements single equipment diagnosis by registering Windows 11 touchpad capability
  in visible foreground window and distinguishing `PT_TOUCHPAD` pointer and legacy wheel as aggregate
  without content.
- Equipment execution kit: Windows binary, collection script, runbook, build identity and SHA-256 package
  implementation
- Generic `inject`, `suppress`, `edge`, `recover`: Not implemented
- production-shaped hybrid mouse source: Raw Input relative move·button, zero-device allowed, current
  packet standard read and 64KiB buffered drain, active touchpad-capable window wheel owner and focus
  restoration; Actual S-A/S-B `agent-session/v13` touchpad wheel re-verification passed

The existing `agent-session` wheel 0 is not evidence of the absence of a Raw Input wheel. At that time,
the raw mapper intentionally ignored `RI_MOUSE_WHEEL` and `RI_MOUSE_HWHEEL`, so the corresponding evidence
conclusions of ADR 0013, 0017 and 0018 are replaced by ADR 0019. Afterwards, `HOOK_AND_RAW` with hook and
raw input wheel `77/77` was observed in standalone `wheel-surface`, and the raw absence hypothesis was
refuted. Still, the two values are aggregates that do not correlate with the same OS event, so they are
not the basis for split suppression/send ownership. ADR 0021 maintained hook-owned payload until v12, and
ADR 0023 replaces v13 active outbound payload owner with touchpad-capable window based on gram13 touchpad
surface results. Raw wheels continue to be counted as diagnostic evidence only.

The current diagnostic contract is `krasis.lab.agent-session/v21`, strict checker
`krasis.lab.agent-session-check/v18`, Phase 0 aggregate `krasis.lab.phase0-check/v17`.
`sourcePipeline.wheel` adds `rawObserved`, `activeHookMoves`, `activeHookButtons`, `windowObserved` and
capture/focus lifecycle to the existing hook/mapping/queue/send counter. Focus restoration failure is
divided into `focusRestoreApiRejected` and `focusRestoreVerificationLost`, and the sum of the two causes
must match `focusRestoreFailed`. v21 maintains the post-hide foreground release outcome of v20 and adds
depth·residence·stale discard of the source queue, applied·retired-drained·rejected sum of destination
input, and peer frame-kind dispatch failure. For each restore failure, a post-hide foreground release
outcome is left, and only capture-retained and thread detach failures are maintained as terminals. These
values are independent aggregates of the active source session and do not prove the same event or exact
equality. `rawObserved>0 && sent==0` is the next safety gate that fails to report to
`raw_wheel_observed_without_forwarding`. v15 does not change the operation of v14 and separates peer reads
into `controlFlow` aggregate after boundary admission, request/grant/entry, source/capture activation, and
local connection interrupt. The supervisor also records the initial value and overall distribution of the
stable failure triple instead of the one goroutine component that terminated first. Stage failure or
not-ready boundary drop is a strict evidence failure. v16 prevents source capture activation failures
confirmed in the controlled menu A/B at local admission before requesting. If the foreground GUI thread is
in menu mode, `blockedLocalMenu`, mouse capture·pressed input·move/size loop, only the corresponding
`blockedLocalInteraction` subtype is incremented and remote requests and entries are not created. Even
after the request is approved, the destination stays at `INBOUND_PENDING` before `LeaseCommit`, and the
cursor rolls back at `LeaseAbort` or EOF when source preparation fails. Menu query failure is fail-closed,
and capture stage failure has a higher priority as a representative failure code than lack of liveness.
v18 briefly connects the capture thread to the input queue of the current foreground thread only when the
normal foreground transition is rejected or verification is lost immediately afterward and retries
`SetForegroundWindow` once. It detaches immediately regardless of success or failure, and if any step
fails, the existing `LeaseAbort` and destination rollback are used. This fallback has not yet been
verified on physical device.

In the manual reproduction of 2026-07-16 gram13 `agent-session/v12`, the active source pointer move `290`
gun and button `4` gun were observed, and move/click/drag operated at HP15, but the hook, composite, raw
wheel, and destination wheel were all `0`. Two-finger vertical/horizontal scroll worked in the gram13
local window. Therefore, rather than considering it as a network or overall hook thread failure, I checked
the Windows 11 Precision Touchpad pointer surface with `touchpad-surface` of ADR 0022. The execution left
`PT_TOUCHPAD` `1850` cases, legacy vertical `396` cases, and horizontal `297` cases `POINTER_AND_LEGACY`,
and the type query failure and foreground departure was `0`. v13 of ADR 0023 uses this system legacy
conversion as window-owned queue ingress in active outbound.

In the `agent-session/v13` re-verification of the 2026-07-16 S-B source and S-A destination, the user
confirmed the destination scroll operation. The source window observation, queue accepted, and sent were
`601`, respectively, and the destination wheel was also `601`. Capture activation/deactivation was `7/7`,
focus restore failure and destination injection failure, and both crash guards remaining were `0`. The
detailed redacted results and remaining gates are owned by
`docs/experiments/results/2026-07-16-study-pair-v13.md`. External mouse duplication, vertical/horizontal
separation, forced foreground departure, and crash/disconnect/lifecycle failure are still awaiting
equipment verification.

The execution of S-B/S-A, which went back and forth 12 times with the CI artifact of 2026-07-17 clean
commit `1a25f16b75ff3d6b5c76ca905e36810bdf7ebe24`, actually confirmed the pointer, button, keyboard, and
wheel transfer and return. The source/destination wheel was `57/57`, the destination entry/return arm was
`12/12`, and injection failure and guard remaining were `0`. However, among the `12` times of source focus
restoration, only `11` times were successful, and once it was merged with the existing
`focusRestoreFailed` and the report failed. To avoid mixing the input delivery defect and the cause of
focus restoration failure, API rejection and verification contention were separated in v14. Details
redacted results are owned by `docs/experiments/results/2026-07-17-study-pair-v13-clean.md`.

Repeated execution of `90s` on the same day with v14 modified build left wheel `155/155`, focus restore
`11/11`, destination entry/return arm `18/18`, but the user observed that some boundary transitions did
not occur immediately and then reappeared. The difference between source boundary intent `22`, destination
entry `18`, capture activation `11` and both session failure cases `7` make the handoff section
suspicious, but causality cannot be confirmed with only v14 aggregate and `peer-session` component.
Detailed records are owned by `docs/experiments/results/2026-07-17-study-pair-v14-intermittent.md`, and
follow-up diagnosis contracts are owned by ADR 0024.

Subsequent v15 control runs left capture activation `14/14` in gram13 without menu, and `0/8` in menu
open. The menu-open execution was HP15 entry `8`, input·revoke `0`, and the source failure 8 case was all
`source-capture/capture-activate/activation_failed`. The details A/B are owned by
`docs/experiments/results/2026-07-17-study-pair-v15-menu-ab.md`, and the v16 blocking decision is owned by
ADR 0025.

2026-07-18 v17 two-phase entry execution left request, grant apply, and source session activation `8/8`
followed by capture activation `2/8`. All failed `6` cases were foreground API rejection, and no
half-entry occurred with source commit/abort `2/6`, HP15 commit `2`, abort rollback restored `6/6`. v18
maintains the normal foreground path first and performs a bounded thread-input attach, single retry and
immediate detach only on rejection or immediate validation loss. The new operation and open actual gate
are owned by ADR 0028.

In the same v18 r3 execution, foreground activation fallback was successful for `9/9`, but restoration of
saved-focus after return was successful only for `1/10`. For all remaining `9` cases, the source hook and
connection were terminated due to API rejection, and during reconnection, the boundary intent `2` case was
discarded as not-ready. v19 maintains normal focus restoration first, and only performs a saved-focus
window thread, bounded attach, single retry, and immediate detach for this rejection/verification loss.
The new operation and gate are owned by ADR 0029.

The execution of 2026-07-18 v19 completed the approved boundary `19/19` and foreground fallback `8/8`, but
only `14/19` and focus fallback `3/8` were successfully restored accurately. restore failure `5` gun and
connection regeneration blank not-ready boundary drop `4` gun remains. v20 separates accurate restore
failure and capture foreground release, keeps recovered/unavailable as degraded, and handles only hidden
capture retention and thread detach failure as terminal. The detailed results are
`docs/experiments/results/2026-07-18-study-pair-v19.md`, and the decisions and new gates are owned by ADR
0030.

The sentinel is not a wheel, but a `MOUSEEVENTF_MOVE|MOUSEEVENTF_MOVE_NOCOALESCE` tagged relative
movement, so it does not create raw wheel evidence. A normal hook swallows your `WM_MOUSEMOVE`, but if the
hook is missing, the cursor may move instantaneously, and pair pure sum 0 does not guarantee complete
harmlessness. Passing requires sentinel health and actual non-sentinel movement or button interaction, and
`NEITHER` that satisfies these conditions is a valid diagnosis result.

The values currently confirmed on the development host are Windows `10.0` build `26200`, `amd64`, general
permission process, and single monitor. This was not reflected in the equipment ledger because it was not
confirmed which equipment it was, H-A/H-B/S-A/S-B. In the same smoke, we confirmed the presence of
low-level keyboard/mouse hook, Raw Input, and `SendInput` API.

1 second bounded `capture` smoke confirmed the installation of two hooks, actual physical mouse movement
and wheel callback, increase in aggregate count, and automatic hook release. The output did not include
coordinates or raw keys. 1 second is not a product performance goal, but an execution boundary to
finitely end automatic verification. Keyboard callback and injected event classification have only been
verified in unit tests, and evidence of actual device input is still required.

`selftest-inject` does not use a zero-delta event and marks two relative moves of `+1/-1` as selftest. In
the past, repeated executions passed on the same development host, but in the latest re-verification of
the current session, the total injected move and marker event of the low-level hook were all `0`, even
though `SendInput` accepted both events and the cursor was also in the original position. The results were
the same when comparing batch relative movement, sequential relative movement, and absolute movement, so
environmental causes, including differences in the current input desktop or Windows policy, cannot yet be
ruled out. Therefore, the current selftest and stress results of the development host are `INCONCLUSIVE`
and must be verified again with new artifacts on the four target laptops.

In the first iteration of `probe`, which executed `selftest-inject` immediately after bounded `capture` in
the same process, `SendInput` accepted two events, but the second hook session did not observe them. Each
hook session creates a new dedicated Windows message-loop thread and discards the thread upon termination,
preventing reuse of the previous session's message queue. The goroutine that posts the termination message
also joins before hook cleanup. The probe itself is executed in the following order: `diagnose`, selftest,
and physical capture. Repeated verification for each target device is still necessary.

Running all four at the same time is not a requirement. Collect `H-A` and `H-B` reports at home and `S-A`
and `S-B` reports at the study cafe, and later compare them to see if they are the same build revision and
experiment conditions. Experiments that require two devices in one location simultaneously are a follow-up
step that addresses peer connectivity and fault paths, and currently, `probe` only tests one device at a
time.

An example of basic collection for each device is in the form of
`krasis-lab probe --device H-A --duration 30s --output H-A.json`. The output parent is created in advance
and a new file name is used for each device. `30s` is not a recommended performance standard, but is just
an example that gives you time to manually operate the pointer, wheel, buttons, and keyboard.

The actual artifact execution procedure and checksum verification are owned by
`docs/experiments/device-probe-runbook.md`.

## Common record items

Every experiment leaves the following items:

- Experiment ID and equipment ID
- git commit or experimental build identifier
- Windows/build and permission levels
- Input devices and display scale
- Readiness and means of recovery
- Reproduction steps
- Observations
- The difference between expectations and reality
- Whether safety constant conditions are violated?
- Check redaction of log and screen recording
- Verdict: `PASS`, `FAIL`, `BLOCKED`, `INCONCLUSIVE`

`PASS` does not mean that it worked accidentally on one device. The same results must be reproducible for
a given combination of equipment and failure path.

## Experiment list

### E0. environmental diagnosis

Purpose: Record input and session conditions for each device without guessing.

Verification items:

- Windows/build and CPU architecture
- Current user and process permission levels
- Active display, resolution, scale and virtual coordinate system
- Input device type and driver identification information
- Ability to detect locking, sleep and session changes
- Availability of input hook, raw input and `SendInput`

Passing conditions:

- Identify environmental differences needed for subsequent experiments without exposing secret values or
  raw inputs.
- Capabilities that cannot be supported are explicitly reported without disguising them as successes.

### E1. Observation of physics input

Purpose: Check whether the down/up and movement events of the keyboard and mouse can be normalized without
missing or duplicating them.

Verification items:

- Built-in keyboard, touchpad and external mouse
- combination of key repeat and modifier
- Fast pointer movement, wheel and simultaneous buttons
- Changed focus and full screen applications
- Different DPI and scaling

Passing conditions:

- Each physical action is consistently mapped to a defined normalized event.
- down/up Detects mismatched or overlapping cases and leaves them as evidence.
- The hook callback does not perform file I/O, network, UI update or blocking operations.

### E2. Synthetic input injection and loop blocking

Purpose: Inject test input into `SendInput` and distinguish the input so that it does not become an
outbound candidate again.

Verification items:

- down/up of general keys and modifiers
- Mouse movement, wheel and buttons
- Actual user physical input during injection
- Missing composite marker, adapter restart and callback re-entry

Passing conditions:

- Synthetic input is delivered to the target application, but is not reclassified as outbound physical
  input.
- If at any stage there is uncertainty about composition, we stop sharing inputs instead of creating a
  forwarding loop.
- After the experiment is over, all injected keys and buttons are released.

### E3. Limited input suppression and automatic dismissal

Purpose: To imitate a situation where destination preparation is confirmed, source input is limitedly
suppressed and recovered safely.

Prerequisites:

- First, verify that the independent watchdog and external recovery means are actually working.
- The suppression target, maximum active period and reason for automatic release are displayed before
  execution.

Verification items:

- normal shutdown
- Force termination of experiment process
- callback panic or adapter error
- stop watchdog heartbeat
- emergency release
- Physical local input coming in during suppression

Passing conditions:

- It does not suppress any input before preparing the destination.
- Local input is automatically restored in both normal and abnormal termination.
- If automatic recovery fails, it is immediately `FAIL` and does not proceed with other experiments.

### E4. screen border intent

Objective: Find the minimum signal that can distinguish between the pointer reaching the edge of the
screen and the actual transition intent.

Verification items:

- Approaching and leaving the left and right boundaries
- Use screen corners, taskbar and scrollbar
- Short movements of the touchpad and fast movements of an external mouse
- Different magnifications and resolutions
- General behavior for manipulating windows at their borders

Passing conditions:

- Boundary sensitivity, dwell or pressure values are suggested as measurement results and are not fixed in
  advance as product constants.
- False positives do not immediately lead to local input suppression, but can be canceled at the `PENDING`
  stage.
- The transition of pressing a key or button is recorded as a separate result and does not determine
  whether to allow MVP.

### E5. `PressedState` and `ReleaseAll`

Purpose: Track injected key and button states in a recoverable manner and release them all after failure.

Verification items:

- Terminate process after key down including modifier
- mouse button down, disconnection, copy
- crash window just before recording and right after injection
- Duplicate releases and already released status
- When physical input and synthetic input come in at the same time

Passing conditions:

- For each crash window, the possible remaining states and the person responsible for recovery are
  documented.
- Even if `ReleaseAll` is run multiple times, it does not create additional inputs or damage the actual
  physical key state.
- If recovery is uncertain, it is not reported as normal completion.

### E6. lifecycle disorder

Purpose: Verify that Windows lifecycle changes do not leave behind stale input states or suppression.

Verification items:

- User locking and unlocking
- Sleep and return
- Log off or end user session
- Separate display or change resolution and magnification
- Shutdown during adapter startup and restart during shutdown

Passing conditions:

- When a lifecycle change is detected, it discards the active experiment state and returns to the local
  input.
- After returning, do not reuse the previous lease, sequence, or pressed state.
- Lifecycle sections that cannot be detected are recorded as support limitations.

### E7. authority boundaries

Purpose: To determine the extent of application programs that regular user processes can actually control.

Verification items:

- General user application
- Administrator privileged application
- UAC prompt
- Windows Secure Desktop

Passing conditions:

- It does not claim to have bypassed a non-functional permission boundary.
- Do not suppress local input on targets that do not support it.
- If an agent or service with administrator privileges is required, raise it as a separate security
  decision rather than as a convenience feature.

### E8. Equipment matrix and long-term stability

Purpose: Weed out implementations that only work on one development machine.

Verification items:

- H-A, H-B, S-A, S-B each input device
- All possible source/destination directions
- Touchpad and external mouse
- Repetitive starting, stopping, locking and sleep
- High input frequency and resumption after long periods of idleness

Passing conditions:

- Results from all target devices are recorded.
- The number of iterations and execution time are determined as realistic values through initial
  measurements and then recorded in the performance budget document along with the source.
- Input losses, stuck key/button, composite loops or recovery failures are left as individual failures
  without diluting them with the average.

## Immediate Stop Conditions

If any of the following occurs, restraint and injection experiments should be discontinued and not proceed
until the cause has been resolved.

- Local keyboard or mouse becomes unusable without external recovery means
- watchdog fails to release suppression
- Stuck key or button that cannot be solved except by rebooting
- Composite input is redirected and repeated
- Actual input is recorded in log or support bundle
- A kernel driver is required to satisfy the support range.
- Secure desktop bypass or privilege escalation is now required as a normal feature.

## Judgment rule

### Go adapter adopted

It is adopted if all safety invariants are reproducibly satisfied with pure Go and thin Win32 calls, and
callback delay and equipment differences are within the acceptable range.

### Native module study

Study only when there are misses, delays, or recovery failures that can be attributed to Go runtime or
callback boundaries and can be isolated to a small C or Rust module. Do not use it as a basis for
transferring the entire product to another language.

### Project interruption or scope reduction

If input suppression cannot be guaranteed to fail-open or a recovery officer cannot be created, automatic
screen screen-edge handoff is halted. In this case, reevaluate alternatives such as explicit shortcut key
switching, remote control without input suppression, or use of existing products.

## Phase 0 completed deliverables

- Filled Equipment Ledger
- Experiment-specific results and redacted evidence
- List of reproducible failures
- Select input adapter ADR
- Support Windows/Privilege Sets Draft
- Performance Budget Metrics
- Decision to proceed with Phase 1, reduce scope, or stop

## Current untested assumptions

- All four units use the same Windows generation and CPU architecture.
- The Study Cafe network allows direct connection between two devices.
- It is possible to install administrator privileges or set up a firewall.
- screen-edge handoff while pressing a key or button can be prohibited in MVP.
- `SendInput` and the user session agent alone meet the expected range of applications.

These assumptions will not be promoted to `Accepted` ADR without Phase 0 results or user decision.
