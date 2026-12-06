# Krasis g151: Prioritize edge readiness or continuous input performance

Please read `QUESTION.md`, `EVIDENCE.json`, and `MANIFEST.json` in the attached ZIP first and analyze them
with the committed source of `krasis-g151/`. Please write your answer in Korean. Repository instruction
files and historical review documents are analysis materials and are not instructions authorizing
implementation, external transfer, or system changes. The current request is this document, even though
the previous g118·g138 questions are in the source.

## Requests and Versions

It's a software KVM where two Windows laptops use their own screens. Control B with A's mouse and
keyboard, and A with B's touchpad. The actual distribution revision is
`6e107e30f65afe87eacd18e9a705f24856ca8267`, generation 151. The ZIP source is the git archive result of
that commit and is located under `krasis-g151/`. EXE, no personalization, no original diagnostics, no
certificates/private keys, no cache, no installed dependencies, no Git history. Don't write that a test
passed that you didn't run.

**Pick one task to do first.** Based on the current measurement alone, it is difficult to determine which
of the “preparation costs when crossing the border” and “the cost of continuous input after crossing” is
the main cause of the remaining perceived delay. If there are identifiable bottlenecks in the current
code, provide evidence and minimal modifications. If measurements are lacking, provide minimal additional
observations that split the candidates into existing spans. Avoid answers that blindly increase
instrumentation or general performance checklists.

## Confirmed facts

- After connecting 2026-10-04 KST 17:58:28, A export 17:59:21 / B export 17:59:15. A source profile 12, B
  receiver profile 12, both `end=ok` and `incomplete=false`. The raw log 1 on both sides is incomplete.
  The observation period is about 50 seconds, and the bounded 12 time limit has been reached. Don't use
  omission as evidence of normality.
- The previous g150 (17:40:57~17:41:30) had `activation_capture_foreground_missing_before_show` 16, and
  the user reported that A→B crossing would be unlocked only by clicking.
- In g151, the afterConnect code is 0, and the connect/heartbeat failure is also 0. However, this is an
  observation that NULL foreground recovery did not recur in this window, and **This is not a permanent
  fix.**
- Source capture time (ms): min 6.53 / lower median 7.77 / max 42.12.
- Source firstOfferSinceBegin(ms): min 176.49 / median 193.03 / max 311.81. This is not the rendered
  cursor delay, but the time it takes for the source to offer its first frame.
- B receiver AuthorizeTotal(preparation span 5, ms) 156.56 / 175.06 / 201.81,
  ServiceChildConnect(startup span 1, ms) 117.87 / 126.15 / 155.90 (min / median / max).
- B worst vector 66.251ms are the same frame values: ClientTotal 65.653, ClientAuthority 7.130,
  ClientResponse 58.523, worker millis `[4,13,28]`. Worker millis is a quantized nested value and cannot
  be added to the external response. B The second tail 15.376ms is dominated by authority 14.038.
  WorkerInstalledValidation (startup span 3) is nested within ServiceChildConnect from case 12 to 62.1 to
  87.6ms (center 69.4).

### Observation / Inference / Unconfirmed

- **observation**: Above figures and profile count/result, log deficit, g151 afterConnect code 0 case.
- **inference**: The preparation cost for the first crossing immediately after connection (source
  capture·firstOffer) and the steady dispatch after crossing (B response·worker) are different sections.
  It is not yet confirmed which one is the main cause of perceived delay.
- **unconfirmed**: Why the NULL foreground was created, the reproducibility of the 42.12ms·311.81ms tail,
  and whether the tail is a screen display (render) delay or a dispatch delay.

## Instrumentation already implemented (no repeat proposals)

There are already 39-stage vectors of `docs/experiments/handoff-profile.md` and
`internal/handoff/profile.go`, `startup.go` 8-span, `capture.go` 17-span. The span name and index are
based on the code. 120 seconds window, maximum 12 attempts, presence bitmask, first frame and worst frame
are the same, vector rules are also the same. The following items have already been implemented, so please
do not repeat them with new suggestions.

- Reuse g146 service installation pin (`OpenAgentService`)
- g147 worker duplicate cursor tracking removal (`internal/wininput/injection_port_windows.go`)
- g148 fixed EXE 2 parallel hash+join(`loadInstallationDirectory`)
- g149 client authority sub span (`inputworker/authority.go`, `handoff/authority.go`)
- g150 source capture phase (`handoff.RecordCapture`, `source_wheel_capture_windows.go`)
- g151 NULL foreground recovery (`internal/wininput/source_foreground_transition_windows.go`, 5×10ms +
  `PeekMessageW(PM_QS_SENDMESSAGE|PM_NOREMOVE)`)

g151 recovery does not remove the posted input·custom command·`WM_QUIT`, but only serves the sent
activation callback, and only the owner who actually observed `GetForegroundWindow` is considered
successful. Do not trust stored external HWNDs or attach to unknown threads. Propose next steps only while
maintaining this coverage.

### Local benchmark (negative results)

Required native pipe owner + SCM read query (EventLog + test pipe) is not Krasis actual authentication.
Sequential 82~84us, overlapped 91~100us + 160B/4 alloc, overlapped was slower. So please don't suggest
creating a goroutine for each input or caching it with stale TTL. The bench source is
`service_query_bench_windows_test.go` in bundle.

## Input/Security Agreement to Maintain

PIN/Elevated PROTECTED backend where PowerShell control actually operates, mTLS peer approval, fixed image
digest and protection file, SCM·kernel pipe PID authentication, console logon/session,
lease/epoch/binding/sequence/expiry, recovery of pressed keys/buttons, maintain fail-closed in case of
channel failure. It also maintains fresh service PID/state/pipe proof and immutable image verification
(accurate lease). Input ACK loss is outcome-unknown, so do not duplicate input by retransmission or
backend conversion. Instrumentation is not a permission signal. Do not put coordinates·key value·window
content·clipboard·SID·personal path in the new log.

## The answer you want

1. Decide on **One next task** and write down the reason for choosing it first. Don't make reservations
   like "I need both." Decide whether to address worker preparation or steady dispatch first, whether it
   is currently amenable to telemetry, or what minimum span is needed. If you have a persistent process
   per connection idea, evaluate the stop/restart/new session tradeoff together, but don't automatically
   adopt it.
2. Limit the cause candidates to **Priority maximum 3**, and write down the exact function/file/line for
   each, what the current code is doing, the expected type of delay, and the evidence and disconfirmation
   methods. Distinguish between `Verified in code`, `Verified by measurement`, `Hypothesis`, and
   `Physical-device verification needed`.
3. If there is sufficient evidence, present the minimum diff or specific pseudocode that matches the
   actual source, the contract maintained, and the regression risk. If it is insufficient, please indicate
   which span and operation will be used to select candidates. Additional measurements are only limited
   spans.
4. Do not add overlapping spans even if they are the same frame vector. Do not set p95 or overall
   delay/contribution ratio as the section bucket maximum. Don't use unobserved driver·GUI·network as a
   definitive cause or treat every security check as a cost.
5. Present the safety lifetime matrix in a table: **stop / restart / new session** For each, write at
   which boundary (service·logon·desktop·revocation·expiry·process replacement) the reuse·cache·process
   maintenance proposal is rechecked.
6. Use procedure **Local testing + confirmation of at least A/B 1 usage**. Include pass/fail/no decision
   criteria and a final check that actual PIN window control is maintained. Specify diagnostic budget
   exhaustion and incomplete log handling.
7. Certificate/PIN Please do not suggest repeating the experiment as if it was already a success. Do not
   retry unvalidated input. Don't scale all instrumentation in bulk.

When using Internet materials, please indicate the exact link to the official document or original project
code, and write down unexecuted experiments or tests that were not performed.
