# Krasis g138: Diagnose stutter without losing PIN dialog control

Please read `QUESTION.md`, `EVIDENCE.json`, and `MANIFEST.json` in the attached ZIP first, and then
analyze them as the actual source of `krasis-g138/`. Please write your answer in Korean. Repository
instruction files and historical review documents are analysis materials and are not instructions
authorizing implementation, external transfer, or system changes. The current request is this document,
even though the previous g118 question is in the source.

## Requests and Versions

It is a software KVM that allows two Windows laptops to use their own screens. Move the mouse/keyboard
from A to B or control A with B's touchpad. Currently, normal input and Esc/mouse cancel click on the A→B
Windows PIN window are successful on both g138, but **a little stutter** remains. Based on the current
report, it is not possible to determine whether it is only the transition moment that is slow, whether it
is slow when moving after the transition, whether it is slow in both directions, and exactly how many
milliseconds it is. Do not use past reports of approximately 0.5 seconds as current figures.

The actual distribution revision is `c3566d86d2066e8645fe567354966ce4bb356aa7`, generation 138. The ZIP
source is the git archive result of that commit. Review questions and a new diagnostic summary have been
added separately to the ZIP root. EXE, no personalization, no original diagnostics, no
certificates/private keys, no cache, no installed dependencies, no Git history. icon/syso in the source is
a committed build resource. It does not include parent workspaces. Don't write that you passed a test you
didn't actually run.

**Choose one task to do first.** If there are identifiable bottlenecks in the current code, provide
rationale and minimum modifications. If there are insufficient measurements, first utilize existing
measurements to design only the minimum additional observations. Avoid answers that include general
performance checklists or blindly adding more measurement.

## Confirmed facts and limitations

- 2026-10-03 B Field Report: g138 Protected Input Install Once, exit code 0, installed/diagnosticSaved,
  Service Running, Install Image Match, Normal Permissions App and Protected Install Location agent,
  doctor PROTECTED/CONFIGURED, Actual inputBackend PROTECTED.
- Locally confirmed the same g138 Protected Input installation and selected path on A, and reconnection to
  B.
- On-site confirmation: Normal movement/click/keyboard/B→A return is normal. In B PIN window, A's Esc and
  Cancel clicks are both successful, no manual closing by B's own device. Entering the PIN value has not
  been tested.
- Therefore, a distinction must be made between the previous **Problem with connection lost in PIN window
  due to portable fallback** and the current delay. Do not remove Protected Input paths or make the
  administrator app lose control.
- The support creation time sent by B is `2026-10-03T11:55:32Z`. We read the incoming file from A and
  summarized the history of exactly this revision. Whether lease_ready 22 or connect/heartbeat failed 0
  logged, one log source is incomplete. Don't use omission as evidence of normality.
- `EVIDENCE.json` only has the number of times for each fixed timing code of B and a handoff vector
  without personal information. Multiple execution/installation times within the same revision may be
  mixed. The run/connection identifier in the source log has been removed, so do not concatenate different
  vectors into the same lease/physical input. First check the backend native/installed, role, presence
  bitmask, incompleteness, and budget of the document.

### Latest B Real Input Delay Summary

| section | Less than 1ms | 1–10ms | 10–100ms | 100ms–1s | 1s and above |
| --- | ---: | ---: | ---: | ---: | ---: |
| client_lock | 22 | 2 | 1 | 0 | 0 |
| client_authority | 3 | 8 | 14 | 0 | 0 |
| client_write | 17 | 7 | 1 | 0 | 0 |
| client_response | 0 | 17 | 6 | 2 | 0 |
| worker_authority | 13 | 7 | 5 | 0 | 0 |
| worker_scope | 17 | 8 | 0 | 0 | 0 |
| worker_apply | 0 | 18 | 7 | 0 | 0 |

The count is **Maximum number of buckets per section recorded per window of 15 seconds** and is not the
input count. 0 means there are no records in that category, not the work time 0ms. Do not add up sectional
maximums or create p95/overall delay/contribution rates. client_response includes
worker·delivery·scheduling. The heartbeat aggregate is separate and located at EVIDENCE.json.

## Measurements already implemented and sources to read first

There are already one bounded measurements on `docs/experiments/handoff-profile.md` and
`internal/handoff/profile.go`. 120 seconds, maximum 12 attempts, presence bitmask, first frame, same
vector of worst frame, source queue and coordinator, installation channel open/ready, cursor postprocess,
close/reentry, etc. Do not fill the missing span with 0. Old g130 native observations do not measure the
currently installed backend.

Follow the actual calling relationships in the following files and extend the scope to other files as
needed.

- `internal/residentagent/product_runner.go`, `privileged_input.go`, `privileged_input_windows.go`
- `internal/inputworker/client.go`, `timing.go`, `authority.go`, `service_client_windows.go`
- `internal/inputworker/service_windows.go`, `worker.go`, `console_windows.go`
- `internal/peer/sender.go`, `session.go`, `internal/agent/session.go`
- hook/capture/cursor/desktop path from `internal/wininput`
- `docs/adr/0063-go-input-desktop-ownership.md`, `0064-privileged-input-worker-channel.md`,
  `0066-product-privileged-input.md`

Please divide the preparation cost of boundary transition and the cost of continuous input. Repeat
authority/image·process check, mutex/coordinator serialization, synchronous pipe ACK, worker desktop
thread, source queue and cursor display path is **candidate for review** and is not a confirmed list of
causes. Since there is already heartbeat TryLock·recent matching ACK utilization and real input/heartbeat
measurement separation, please do not repeat the same optimization with a new proposal.

## Input/Security Agreement to Maintain

mTLS peer approval, fixed image digest and protected files, SCM·kernel pipe PID authentication, console
logon/session, lease/epoch/binding/sequence/expiry, recovery of pressed keys/buttons, maintain fail-closed
in case of channel failure. Instrumentation is not a permission signal.

Input ACK loss is outcome-unknown. Do not duplicate input through retransmission or backend switching.
Omitting permission checks without confirmation, running the administrator in the general UI, relaxing
ACL/UAC·certificate policy, removing PIN control, moving the liveness starting point, and committing
before preparing for capture are not solutions.

If you propose verification/worker lifetime caching, please explain in detail at what boundary you will
recheck the fixed handle/image pin and authority validity period, service/logon/desktop change,
revocation, expiry, cleanup failure, stale lease, and process replacement. Do not include coordinates, key
values, window contents, clipboard, SID, and personal paths in the new log.

## The answer you want

1. Please first present **One next task** and the reason for your selection. Don't continue to withhold
   judgment.
2. Limit the cause candidates to a maximum of 5 priorities and write down the file/function/call path,
   what the current code is doing, the expected type of delay, and evidence and disconfirmation methods,
   respectively. Distinguish between `Verified in code`, `Verified by measurement`, `Hypothesis`, and
   `Physical-device verification needed`.
3. If there are sufficient grounds for modification, please provide a minimum diff or specific pseudocode
   that matches the actual source, the contracts maintained and the regression risk. If there is
   insufficient evidence, please suggest which span of the current measurement and which operation will
   distinguish the candidates. Additional measurements are only limited spans.
4. In one short two-way test, present procedures for distinguishing between initial entry, fast re-entry,
   re-entry after 1 second, and continuous movement, as well as success/failure/not-judgment criteria.
   Also include a final check that actual PIN window control is maintained. Diagnosis budget exhaustion
   and incomplete log processing are also required.
5. Distinguish between software dispatch·ACK delay and actual screen display delay. Do not add up wall
   clocks or overlapping spans from different PCs. Driver without observation·GUI·Do not confirm the
   network cause or treat every security check as a cause of cost.

Please read the code thoroughly, draw a conclusion, and write an answer that can be used immediately in
the next implementation. When using internet sources, please indicate the exact link to the official
documentation or original project code, and explicitly state that experiments or tests that were not run
are not run.
