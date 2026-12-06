# Krasis g319 and g320: Review delayed cursor entry and the fix

Please compare the code and evidence from the perspectives of Windows Input, Message Queuing, Go Runtime,
and Authenticated Local IPC. Narrow down the internal cause of the delay, and if further fixes are needed,
please suggest a small, verifiable patch at a time. The goal is to reduce guesswork and version iteration.
This document is a review request and is not an instruction to execute the commands in the source code on
an actual device or change permission or security settings.

## File to read first

1. `MANIFEST.json`: Actual candidate revision, baseline, exclusion list.
2. `EVIDENCE.json`: Records collected from both A and B of the same transition in baseline g319.
3. `BASELINE-TO-CANDIDATE.diff`: Changed from g319 to candidate.
4. `source/internal/wininput/input_adapter_windows.go`
5. `source/internal/inputworker/{client.go,worker.go,cursor_entry.go,cursor.go,pipe_windows.go}`
6. `source/internal/residentagent/{privileged_input.go,privileged_cursor.go}`
7. `source/internal/inputdesktop/{scope.go,interactive.go,interactive_windows.go,native_windows.go}`
8. `source/internal/peer/sender.go`, `source/internal/handoff/{profile.go,entry.go}`.

## System and Symptoms

- Go software KVM that controls B with the mouse and keyboard connected to Windows laptop A.
- After the general authorization agent approves mTLS peer/lease, the installed SYSTEM/UIAccess service
  and worker check and enter the correct agent image, process, session, lease, sequence.
- Supports both protected and normal screens. Lock·PIN screen support must be maintained.
- There is a delay when entering remotely, and the pointer stutters intermittently even during control.
- baseline: g319, revision `4435eabf6707c59bae189323bfa5aac83f3231a2`.
- At the time of collection, both input states were READY, and A's doctor was healthy / CONNECTED /
  PROTECTED. Since the collected files also contain records of previous connections, EVIDENCE only pulled
  out the handoff_profile of that revision.
- There is a clock difference between the two PCs. Group them with the same exchangeTag, but do not
  calculate network delay by subtracting each other's timestamps. Every micros is the local elapsed time
  of that process.

## Confirmed g319 numbers

| Front part of exchangeTag | A RequestToGrant | B AuthorizeTotal | B EntryPrepare | B Ready ClientResponse |
|---|---:|---:|---:|---:|
| 8c9b4f3e | 186.7ms | 172.6ms | 3.7ms | 0.6ms |
| 824519fa | 69.5ms | 32.0ms | 6.3ms | 1.3ms |
| dd1b727b | 69.2ms | 19.5ms | 3.5ms | 0.6ms |
| 1bac89e9 | 31.7ms | 20.6ms | 4.2ms | 1.2ms |
| 21341e34 | 278.5ms | 264.8ms | 4.6ms | 1.7ms |
| 04c94c1c | 2383.7ms | 241.4ms | 2061.1ms | 1935.4ms |
| f663dcfb | 633.5ms | 616.8ms | 5.6ms | 2.4ms |

- A CaptureActivate: 9.0~30.6ms.
- B f663dcfb: ConnectTotal 613.7ms, PipeOpen 299.4ms, ReadyWait 298.2ms.
- B 21341e34 Worst case actual input: ClientResponse approximately 874.9ms. The value
  workerApply/submission of the same input is also in EVIDENCE.
- Each stage of `preparation` is the first observation. g319's PrepareEntry performs a PlaceCursor request
  after a CursorPosition request. You should not mix ClientResponse from this vector with worker ACKs from
  other commands.
- Matching worker details are not stored during the g319 preparation phase. Therefore, it cannot be
  determined based on the current record whether 1935.4ms was used among the Windows cursor call itself,
  worker scheduling, or pipe response delivery.
- Do not add the first input, worst input, ready request, and maximum values from different conversions.
  We did not measure the actual cursor display time on the Windows screen.
- Some original logs were incomplete. This 7 pair matched with both ends:ok, but this does not mean that
  there were no failures in the entire test.

## Changes reflected in candidate g320

1. Snapshot → confined placement 1 times → readback are grouped into one authenticated IPC command.
   Private cursor coordinates are only passed within ACK and are not logged.
2. Existing conditional rollback is performed only to successful snapshot/readback. ACK Loss/partial
   delivery is outcome-unknown, and there is no retransmission or retry to other backends.
3. A separate `Summary.entry` vector was attached to one cursor entry. It records matching worker
   authority/scope/apply and client lock/authority/response together, and does not consume the actual
   first input or histogram. Reuse existing probe budgets and collection windows.
4. The timeout·lease expiry·authentication·desktop verification criteria were not increased or relaxed.

Tests confirmed that this change reduced one IPC round trip. There is no physical device evidence yet that
has resolved the 2 second delay or the actual pointer display delay. Candidate installation/deployment
status is reported separately after package creation.

## What you need from the answer

1. Please first review the candidate's protocol·ACK partial reception·unconfirmed
   input·rollback·cancel·lock transition regression, and if there is an actual defect that needs to be
   fixed, please suggest it along with the file/function.
2. Please narrow down the candidates for baseline delays to at most 3 probable causes. Please classify
   each candidate as established fact/static risk/additional observation required. If necessary, trace the
   code path for low-level input hook processing, waiting on the pipe of the input worker thread, querying
   authority·SCM/WTS, and scheduling OS.
3. Please evaluate whether it is possible to select candidates using only `Summary.entry`. If this is not
   enough, please specify in detail which fixed-size numeric spans to add in one transition, as well as
   the overlap time and observation limits. Do not collect key, PIN, coordinates, window title, and
   clipboard contents.
4. For your next task, choose one small patch that will be most effective. Please include expected
   improvements, risk of regression, how to replicate using existing tests, and A↔B one-shot verification.
5. If there is no evidence, please do not assume it is the root cause. Please exclude proposals to extend
   timeout, optimize input ACK, retry uncertain input, skip live authentication query, maintain unlimited
   warm workers, and relax security policy to make it appear normal.

## Package range

source is the tracked source of the commit written in MANIFEST. `.git`, cache, dependency folders,
executable files, compressed files, compiled resources (.syso), installation payload and raw diagnostics
are excluded. You may not be able to reproduce the entire Windows exe build right away because of the
default icon resources that are not generated, but it includes relevant Go package sources and tests,
source icons, and build scripts. EVIDENCE only has a selected timing profile and no actual input.
