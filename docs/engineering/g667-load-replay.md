# g667 one-sided load replay

Run from the repository with Python 3.9+, Git and Go. The optional comparison
requires the local g665 commit `bce5250c28a4072326ab07268803261d9a947029`.
A shallow clone may only have the current revision.

```sh
python3 scripts/test-load.py --case idle --case receiver-mixed --seconds 3 --repeat 2
python3 scripts/test-load.py --compare --seconds 2 --repeat 2 > load.jsonl
go test ./internal/agent -run '^TestLoadDetectsInterruption$' -count=3
```

The comparison extracts the pinned Go sources to a temporary directory,
copies the two load tests into that tree and builds two test binaries. It
alternates version order each repetition. No branch switch or installation
is needed. Send JSONL output to a location outside the repository for storage.
The default matrix contains 11 cases. Select individual cases with repeated
`--case` flags. A run lasts 1–60 seconds plus setup and worker shutdown.
Repeat 1–20 times. The test limits each endpoint to two Go execution slots.
Keep power mode and background activity comparable across runs.

| Case | Work initiated on the selected endpoint |
| --- | --- |
| idle | Input only |
| sender-build / receiver-build | Two CPU workers and repeated offline compilation and testing of two temporary Go packages with changing source |
| sender-memory / receiver-memory | Touch 8 MiB per cycle, retain up to 64 MiB and force GC every four cycles |
| sender-files / receiver-files | Create, enumerate, search and remove 64 temporary source files per cycle |
| sender-transfer / receiver-transfer | Copy a 2 MiB file clipboard ZIP over a second local HTTPS connection, validate with Krasis and write a temporary copy |
| sender-mixed / receiver-mixed | Run the four profiles concurrently |

## Scope and interpretation

Two processes run real agent sessions over loopback with temporary mutual TLS
credentials, the production source queue, boundary handoff, input batching,
250 ms heartbeat and 2 s timeout. They share a host and its resources. No OS
hooks, real clipboard, paired devices or production file-transfer consent and
pacing are involved. The test uses a lightweight heartbeat meter on both builds.
It does not load the resident desktop diagnostic sampler. Memory churn exercises
the process heap without trying to exhaust physical RAM.

Offer five unit moves every 10 ms and a key pair every 50 ms. Fixed deadlines
allow catch-up after scheduling delays. A final unit move confirms delivery
after the last release. Each row reports the following.

- `p50_us`, `p95_us`, `p99_us` are nearest-rank source offer to simulated
  receiver move callback latencies. Each merged unit receives the batch's
  timestamp. This uses the same host wall clock across processes. Discard
  runs spanning a clock adjustment. Negative intervals fail the run.
- `sender_schedule_max_us` measures generator lateness separately.
  Each endpoint reports maximum pulse timer lateness, heartbeat counts and
  completed workload cycles. Compare cycle counts when interpreting variability.
- `disconnects` counts at most one interruption per trial. Incomplete delivery
  before session termination counts as one. The expected close after full
  delivery counts as zero. An interrupted trial covers only delivered moves.
  A setup error, deadline, invalid key order, missing workload or unverified
  cleanup invalidates the trial. The negative control closes the receiver socket
  after 100 moves and requires detection.
- Standard error summarizes interruptions and the median of per-run P95s.
  Standard output contains one JSON object per valid trial. Any interruption
  produces a nonzero exit after the matrix. Invalid trials stop the runner.

Use repeated matched runs to investigate regressions. A clean loopback run
cannot establish behavior under Wi-Fi loss, native input stalls or system-wide
memory exhaustion. No production timeout or scheduling policy changes here.

## Initial Linux comparison

Go 1.27.5, two seconds per trial, two trials per version and case.
All 44 trials delivered 1,001 unit moves and 40 key pairs each. No unplanned
termination occurred. The separate socket interruption check detected three
out of three forced interruptions. Values below are the median run P95 in ms.

| Case | g665 | g667 |
| --- | ---: | ---: |
| idle | 0.769 | 0.918 |
| sender-build | 4.352 | 2.838 |
| receiver-build | 26.776 | 27.295 |
| sender-memory | 0.189 | 0.203 |
| receiver-memory | 0.210 | 0.391 |
| sender-files | 0.176 | 0.156 |
| receiver-files | 0.171 | 0.202 |
| sender-transfer | 0.174 | 0.176 |
| receiver-transfer | 0.175 | 0.171 |
| sender-mixed | 1.473 | 0.557 |
| receiver-mixed | 29.751 | 29.355 |

The g667 receiver-mixed runs had P95s of 28.007 and 30.702 ms. The maximum
heartbeat timer lateness across the two-second g667 trials was 21.058 ms. The sender's
generator can also wake late before input is offered. Sender-build reached
42.300 ms of generator lateness. The two effects need separate tracking.
These short runs give a baseline for investigating input latency. They do
not identify the cause of field disconnects or establish a version speedup.

The ten-second receiver-mixed follow-up delivered all 5,001 moves and 200
key pairs in each of four runs. P95 was 28.030 and 28.382 ms on g667 and
28.955 and 29.794 ms on g665. Maximum g667 timer lateness reached 38.728 ms.
Use `--compare --case receiver-mixed --seconds 10 --repeat 2` to repeat it.

## Receiver stall check

Use the opt-in `receiver-stall` case to pause the first pointer callback
after 25 unit moves for 1.35 seconds. This is a simulated input adapter
delay. The TCP connection, authenticated heartbeat reader and sender keep
running. The standard 11-case matrix excludes this deliberate pause.

```sh
python3 scripts/test-load.py --case receiver-stall --seconds 2 --repeat 3
python3 scripts/test-load.py --compare g668 --case receiver-stall --seconds 2 --repeat 2
```

The second command also tests pinned g668 (90e02b30). It exits nonzero
if either generation disconnects. Compare delivery counts and queue peaks
before interpreting latency. A disconnected receiver records only the moves
delivered before the interruption. Each endpoint reports its negotiated
pressure capability and maximum number of occupied queue slots.

In two Linux loopback comparisons, g668 filled all 64 slots and stopped with
`backlog_timeout` after 25 moves in both trials. g669 peaked at 47 slots
and delivered all 1,001 moves and 40 key pairs in each trial. The g669
input P95 was about 1.25 seconds because the mock receiver was blocked.
This reproduces one failure path. It cannot attribute disconnects on
physical machines to that path without matching diagnostic evidence.

## g671 link checks

```sh
go test -race ./internal/agent -run '^Test(SilentSenderSameStream|JoinedAgentsRecoverAfterBlockedPulse|TCPResetDuringHeldKey)$' -count=10
go test ./internal/transport -run '^TestLinkChecksFallBackToPressureOnlyPeer$'
```

The first two agent tests use virtual time and framed pipes. They exercise a
2.05 s one-way pause with a fresh grant on the original stream, missing and
incorrect responses, legacy expiry, and two joined agents with a stalled write.
The TCP case resets a loopback socket after a simulated key-down. It requires
exactly one release before native owner retirement. None of these tests inject
desktop input or reproduce an entire machine being suspended.

## g672 concurrent file and clipboard load

```sh
python3 scripts/test-load.py --case sender-background --case receiver-background --seconds 5 --repeat 3
go test ./internal/peerupdate -run 'Test(ClipboardSlices|LargeClipboardPost|FilePacing|SustainedPressure)'
go test ./internal/residentagent -run 'Test(BackgroundPressure|AcceleratedPulse|SummaryCoalescing)'
```

Each optional case runs the 2 MiB TLS file copy and an independent 16 MiB
clipboard ZIP stream on the named endpoint. The clipboard worker alternates
busy and clear pressure signals and checks all bytes and archive validity.
The file copy uses the existing TLS fixture. The checkpoint scheduler and
clipboard HTTP publication are tested separately. Check both cycle counts,
zero disconnects, complete input, input P95 at most 30,000 microseconds
and both tick P99 values at most 100,000 microseconds. These short loopback
runs do not measure native clipboard access or actual desktop update installs.

## g675 stability checks

Run on an otherwise available Ubuntu or Windows host with 1–64 logical CPUs.
The saturation test deliberately occupies every CPU at reduced process priority.
On Windows use Git Bash and replace `python3` with `python` if necessary.

```sh
bash scripts/test-recovery.sh
python3 scripts/test-load.py --stability
```

CI runs both commands on the Linux and Windows jobs. The recovery script
requires all named cases to pass, including three repetitions of each of
eight fault scenarios. Virtual time delays watchdog delivery across 20 short
pauses while holding a key and then advances beyond expiry. Other checks
exercise a blocked heartbeat writer, a silent peer, a socket reset and a
verified capture restart. The receiver must release the previous key exactly
once before the next grant's key-down. The negative control must detect
an interrupted stream. These tests simulate scheduling gaps and native owners.
They do not suspend the OS or install keyboard hooks.

The fixed stability matrix builds the current agent test executable once.
A separate CPU worker exits on pipe closure or the two-minute test deadline.
System CPU utilization is measured across each trial from Linux /proc/stat
or Windows GetSystemTimes deltas. Linux excludes I/O wait from busy time.
An average below 95% fails the trial. This measures the host, including
unrelated work. It does not attribute 95% CPU usage to Krasis.

- Three five-second trials per endpoint combine host saturation with memory
  churn, temporary file I/O and TLS copies on that endpoint. All three jobs
  must complete work. Each trial requires 2,501 moves and 100 ordered key
  pairs, zero drops, input P95 at most 30 ms and timer lateness P99 at most
  100 ms per endpoint. Key codes cycle across eight values. The test checks
  both key edges at the exact cumulative movement and rejects intervening moves.
  At this duration per-trial heartbeat P99 normally equals the worst tick.
- Three separate three-second trials inject a 1.35-second receiver callback
  stall. Require complete ordered delivery and timely heartbeat scheduling.
  The artificial pause is included in the reported latency. The normal
  30 ms input threshold applies only to the combined load trials.
- Twenty loopback listener process restarts under CPU saturation measure
  listener readiness through authenticated supervisor activation. Report
  nearest-rank P95 and maximum in microseconds. The existing two-second
  per-restart limit remains in force. This excludes startup before binding
  and subsequent desktop input setup.

Treat missing evidence or a failed threshold as a failed run. Retain the
JSON rows and rerun on a comparable host for diagnosis. Reverting the g675
test and workflow changes restores the previous checks without migrating data.

### Local g675 measurements

Linux, 12 logical CPUs, Go 1.27.5. Two passes of the combined input matrix
produced 12 five-second trials with average host CPU between 99.39% and
99.81%. All 30,012 moves and 1,200 key pairs were delivered with zero
disconnects. The largest per-trial input P95 was 2.927 ms. The largest
endpoint timer P99 was 67.513 ms. Six deliberate receiver stalls also
completed with zero disconnects. Their input P95 was approximately 1.2 s.

The final run included 20 separate process restarts at 99.61% average CPU.
Readiness to authenticated supervisor activation had P95 255.56 ms and
maximum 258.51 ms. These are local loopback measurements. Windows execution,
real radio conditions and native input latency require separate evidence.

### Windows scheduler observations

In initial Windows CI, continuous synthetic hashing reached 100% CPU but
sender input P95 reached 35.163 and 32.661 ms. After extending the existing
Windows thread priority scope to the FIFO sender, ordered dispatch and
heartbeat worker, another run measured 30.766 ms and timer P99 117.655 ms.
All three failed the release checks despite complete delivery.

The Windows CPU load generator now offers a scheduling point after each
1 MiB of hashing with SleepEx(0, false). There is no timed sleep. The worker
count, minimum measured CPU utilization, concurrent jobs, input stream and
latency limits are unchanged. Set KRASIS_LOAD_CONTINUOUS=1 to reproduce
the continuous hashing variant locally. A pass with scheduling points does
not establish latency bounds under uninterrupted Windows CPU contention.
