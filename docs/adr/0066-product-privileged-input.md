# ADR 0066: Product leases use the installed input service

## Local follow-up: Attribute a blocked trust lock-file validation

The g352 trust expiry identifies `prelock_lockfile_acl`, but that step includes
file metadata, current-process identity, GetSecurityInfo and descriptor checks.
It cannot by itself show that the ACL query, token lookup, GC or disk caused
the delay. Retain the full enclosing duration and add only four fixed active
details: `prelock_lockfile_info`, `prelock_lockfile_owner`,
`prelock_lockfile_acl_query`, and `prelock_lockfile_acl_check`. They identify the
call about to run, including any scheduling pause before it; they do not supply
independent durations, raw Win32 errors or proof of a syscall's internal cause.

The existing-file read branch passes an optional observer through the same
file-handle validator. Metadata, reparse/hard-link refusal, fresh process owner,
fresh handle ACL query and canonical descriptor checks remain in the same order.
Creation/protection and unobserved callers are unchanged. No SID, descriptor,
path, verdict cache, retry or extra native call is introduced. The observer does
not alter trust freshness limits, lock acquisition, lease authority or cleanup.

Local tests verify accepted handles, nil/closed handles, rejection of a changed
noncanonical ACL and hard links, preservation of the enclosing trace interval,
fixed active-code projection, and sanitized export with private fields removed.
Peercredentials, truststore, productlog and residentagent package tests and vet
pass, along with focused race/checkptr tests for the new validation, trace and
export cases. Tests accept zero-duration samples on Windows rather than
requiring its timer to advance within a synchronous call sequence.
The local patch is not deployed: both PCs retain g353 for its pending movement
trial. Neither this attribution change nor the prior short READY baseline
establishes that movement jitter or trust-freshness expiry is solved.

## g353: Reuse immediate auxiliary control exchanges without caching trust

Inspection of the captured A syscall profile shows repeated trust/certificate
file work under auxiliary HTTP handling. The client previously disabled HTTP
keepalive for both bulk and control traffic, so a status request and its
following app-open poll each repeated TLS authentication. This is avoidable
background work, not proof that those handshakes caused the g352 trust expiry.

Reuse one idle connection in the dedicated status/app-open transport, bounded
by the existing one-second server idle policy. The two-second poll cadence,
handler's fresh authorization on every request, TLS pinning/configuration,
timeouts, separate bulk transport and independent clipboard lane remain intact.
Only immediate exchanges can benefit; a long authorization check or idle gap
can still require a new connection. Connection reuse is not a cached trust
verdict or a liveness renewal. Retain ordinary unknown-result handling and do
not add retries or idempotency headers to launch mutations.

Real loopback TLS tests show three immediate control requests using one
connection; two bulk requests still use two separate connections. Revocation
on the reused socket rejects the next request, and explicit idle-pool closure
forces a new TLS connection. A server that accepts a launch POST and closes
before replying sees that POST exactly once. These are local connection and
failure-policy checks, not evidence that real-device jitter or trust expiry
has been fixed. The g353 bundle also includes the separately validated cadence
and proven-unsubmitted heartbeat changes.

## g353: Skip maintenance only when the native pipe proves no submission

Fresh g352 paired collection `e8d3d44cc5a176b80aa1a14599346460` supersedes the
initial READY-only snapshot. A fails source capture at 11:51:06.0049586 UTC;
the matching fixed codes identify a heartbeat write timeout, not a reply
timeout. The preceding GC trail has a total/stopping pause in the 100ms–1s
bucket and 704545us maximum timer lateness. B observes remote EOF while both
services remain READY. A separately expires trust at 11:54:03.5798612 UTC while
`prelock_lockfile_acl` is still reading. That second cause remains open and is
not explained by the earlier GC sample or by the ICMP observations.

Inspection finds a definite pre-submission path: the native pipe can detect
an expired write deadline before calling WriteFile, but previously returned
the same undifferentiated timeout as an attempted write. The source client
then fenced its capture owner even for optional heartbeat maintenance. Mark
only native pre-submission deadline rejection with a private typed proof and
recheck immediately after event/pin setup before kernel submission. A generic
zero-byte timeout, failed SetWriteDeadline, partial write or canceled submitted
operation cannot establish that proof.

Under the existing source command mutex, only a heartbeat with that proof and
zero returned bytes discards its unsent sequence and preserves the owner. It
returns the existing unsent-expiry result to the heartbeat poller, records
`installed_source_heartbeat_unsent_expired`, and creates no ACK, pending request,
traffic or idle renewal. Later maintenance uses a fresh command; nothing is
replayed. All attempted/partial writes and ordinary commands keep their current
failure/fencing policy, including native causes. Active and standby worker
deadlines, peer timeout and lease authorization are unchanged. Old g352 logs
cannot prove whether their failed write was submitted; the new classification
fixes the reproduced path, not every source/trust failure.

Local validation: inputworker and productlog package tests pass; inputworker,
productlog and residentagent vet pass. Focused inputworker race/checkptr checks
pass for native pre-submission rejection, expiry during event/pin setup,
unsent-only sequence preservation, later fresh maintenance and unchanged
unknown/partial/ordinary-command failure. The fixed event survives sanitized
export. The initial combined run's residentagent discovery test fails in its
same-identity loopback fallback case; its isolated rerun and a subsequent full
residentagent package run pass without discovery-source changes. Preserve this
transient validation failure rather than attributing it to the IPC patch.
The change remains local under g353; packaging and device validation follow
the separate auxiliary connection-cost review. No API, storage or runner change.

## g353: Distinguish input arrival cadence from dispatch cost

The user reports jitter after entry as well as at entry. g352's independent
peer/gateway probes expose round-trip variation, while its ordinary receiver
input dispatch remains much shorter than the grant wait. Existing dispatch
histograms cannot show gaps followed by compressed input delivery.

Add an optional, fixed-size cadence profile to each retained source/receiver
handoff. Existing input sampling records local start-to-start gap counts in six
fixed buckets and one maximum gap with its matching preceding dispatch and
between-dispatch spans. No input value, action kind, coordinates, endpoint,
frame identifier or absolute timestamp is retained. The receiver boundary is
before coordinator admission after a complete frame read; the source boundary
is before coordinator admission after dequeue/validation. Intentional idle and
other frame work remain in the gap, so it cannot be called pure network latency
or a direct stutter count. Compare host-local distributions without subtracting
opposite-PC clocks or independent maxima.

Reuse the existing collector mutex and 12-attempt/120-second lifetime. First
starts do not fabricate intervals. Missing completion, overlap, reversed times
or out-of-window spans are counted as skipped. Counter overflow stops counting;
retirement copies the fixed profile once. Late callbacks cannot change the
frozen record or a newer attempt. No wire, input ordering, authority, timeout,
dependency or runner change. g352 stays deployed while its physical trial is
pending. This cadence addition alone is not a claimed performance fix; the
separate maintenance admission change has its own validation above.

Local validation: handoff, productlog, peer, agent, residentagent and localapi
tests and vet pass. Focused handoff/productlog race checks pass, including
retirement concurrent with eight in-flight completions. Tests cover bucket
boundaries, matching maximum-gap parts, incomplete/reversed/expired samples,
late and duplicate completion, saturation, immutable retirement, attempt reset
and sanitization of unknown private fields. The cadence helper adds zero
allocations per sampled input in AllocsPerRun. Focused cadence tests pass again
after clearing the retained sample reference at retirement. Native packaging,
UI tests and physical verification are deferred because this diagnostic-only
addition is not being deployed during the pending g352 trial. A final live
check still reports A g352 healthy/CONNECTED with RUNNING protected service,
and B g352 ONLINE/IDLE. No g353 rollout, push or release has occurred.

## g352: Leave the preparation budget before a moderate approach reaches the edge

The successful g351 lock/PIN/login trial still leaves user-observed jitter
during movement after entry. Its retained ordinary handoff profiles show
3773us maximum source dispatch and 15369us maximum receiver dispatch; source
runtime queue residence reaches 19910us. These do not measure transport or
display latency and cannot explain away the report. The later protected-desktop
phase lacks matching profiles because the existing attempt limit was exhausted.

Separately, a deterministic ongoing 1px/ms approach shows that the 250ms
prediction admits preparation only 240ms before crossing, while optional local
preparation may take 300ms. Increase the prediction lead to 500ms, leaving 480ms
in that model. Keep the 192px/quarter-width fallback, three-quarter-width cap,
sample validation, approach suppression, bounded queue, cooldown, freshness,
candidate lifetime and independent lease authorization. The tradeoff is earlier
unused preparation within the same resource limits. Fast warps or slow hint
delivery can still need cold entry; no latency guarantee follows from this test.
Reverting the preview constant restores the previous tuning without state or
wire migration. Moving-input jitter and the earlier heartbeat failure remain
separate open investigations. Device results are recorded after deployment.

Local validation: preparation geometry/queue/renewal tests pass, including the
new both-direction ongoing-approach regression that fails at the old lead.
Agent, peer, handoff and localapi tests and vet pass. The change does not modify
the public API, wire format, storage, timeout, runner or dependency contract.

Rollout verification: both PCs report g352 revision
`56457e8d29bc31f3b3572544be16f0eea5a58462`. The workspace build, 85 frontend
tests, native build, update-package test and package check pass. Four independent
SHA-256 values match SHA256SUMS: UI
`018ec2bada727d1d7c125fa83c7f64cab67f1a8a10d9d4f78ec66126a3a7d83f`, agent
`e9238fa2ed5cab7f5a97989fdff0597f309e8e44f02f3e3668bc08ae67388e42`, CLI
`3b0ab4ed32a1649929152f6ea8d2058a183fa8549036131106fe57e5835e851e`, installer
`3b9d532dbed7b6b10ea79c720680d04fa9f4c7315aef2095efdbf31e573f30ad`.
Offline update verification accepts the 27788525-byte bundle. B transfer
`867faec08a17cf4d3fb463b093aca8e3` reaches UPDATED before A UI replacement.
After replacement A is LOCAL; one saved-profile connect request restores
CONNECTED. A doctor is healthy, PROTECTED and CONFIGURED with matching UI,
agent and installed builds. B version inspection is ONLINE/IDLE at the same
revision. Paired collection `921f4354c1b62b3bbec389652438a7be` confirms both
install receipts at result 0/complete/not_needed and both input/service receipts
READY, with no current-build fault/process-failed/session-failed event in the
export. These are deployment checks only; physical latency improvement and
the user-reported moving-input stutter remain unverified. No push or release.

Independent link observation: paired collection
`3ba5c04917896e2a8cd9e54dcb844782` contains one completed g352 ordinary pair,
not confirmation of the requested full physical trial. Its source grant wait
is 107786us, TCP estimated RTT 110821–111300us, receiver request processing
27998us and receiver worst input dispatch 10910us. Counter differences report
zero retransmitted bytes/timeout episodes. Worker preparation is already
claimed from a 1426787us-old candidate with no measured preparation-lock wait.
This sample does not support preparation overlap as the whole remaining delay.

An independent 12-packet ICMP probe of the actual established peer socket's
remote address observes 7–196ms round trips. Eight alternating gateway/peer
rounds observe 6–65ms successful gateway responses plus one 500ms timeout;
peer responses in those rounds take 10–46ms. Numeric observations and limits
are retained in `docs/experiments/g352-link-probe.json`. The saved profile
address on this listener is local, so its initial self-probe was discarded;
it cannot be used as evidence of a fast peer path. This measurement bypasses
Krasis input handling but includes ICMP response scheduling. It exposes an
independent latency variation, not proof of application packet loss, a specific
Wi-Fi defect or an exclusive cause of stutter. No network or power setting was
changed. Keep g352 fixed for the pending movement trial before attributing any
benefit or rolling out another performance change.

## g351: Observe the live TCP socket without attributing application delay to loss

Paired g350 collection `cca26e51fe8aee9d36a24c7312c8c1ee` contains three
matching completed ordinary source/receiver exchanges. Source grant waits are
306889us, 627934us and 270036us; the corresponding receiver request handling
spans are 33530us, 206887us and 28842us. The second receiver admission records
175135us of overlap with optional preparation. Its preceding frame dispatch
takes 445us; the other preceding dispatches take 587us and 0us. These samples
do not establish long preceding-dispatch blocking as the explanation for the
remaining source wait. They do not isolate transport loss or permit subtracting
opposite-host clocks or nested durations.

A's local runtime trace saved at approximately 11:03:40 UTC contains the first
of those slow exchanges; its synchronization anchor is 11:03:34.3200044 UTC.
Offline scheduler, synchronization, network and syscall profiles were inspected.
The source reader is waiting in the TLS/socket read path during the grant wait,
with a separate approximately 29ms source activation wait after reading it.
Aggregate scheduler delay across the captured interval is approximately 86ms;
it is not a single process pause or a measurement of network RTT. This trace
does not explain the full grant wait with a long GC stop. Both input/service
receipts remain READY in later collection `dc27dbe88b00a240a5cd613447b023d5`,
with no new session failure in that snapshot. The physical lock/PIN trial is
still pending, and the paired g349 heartbeat failures remain unresolved.

The next diagnostic slice samples read-only TCP_INFO_v0 statistics on the source
socket before the request and after its matching full grant. Bounded optional
profiles retain estimated/minimum RTT, query costs and counter differences for
retransmitted bytes and timeout episodes. Missing queries stay absent; counter
decreases remain unknown. The collector's existing attempt/window budget limits
query count. No traffic, peer frame, socket-option setting, authority decision,
input ordering, timeout or failed-input classification changes. The numeric
profile cannot by itself attribute retransmission or latency to a single frame.
The running g350 pair was retained during local validation; application is
recorded separately below.

Local validation: transport, handoff, agent, productlog, localapi and
residentagent tests and vet pass. A real authenticated loopback socket query
returns estimated/minimum RTT values of 176/78us and 117/43us, validating the
Windows control code and structure layout on this machine. Unit tests cover
foreign grants, query failure, counter decrease, bounded source-only sampling,
late results after retirement, both production wrappers across reconnect and
sanitized numeric projection. Loopback validation does not establish the TCP
behavior or latency benefit of the real two-PC connection. The g351 physical
lock/PIN trial remains pending; authority policy is unchanged.

Rollout verification: both PCs now report g351 revision
`63004ece3b017c970dd79f801c7d67274064f875`. The workspace build, 85 frontend
tests, native build and update-package check pass. The four independently
hashed executables match SHA256SUMS, and offline update verify accepts the
27788536-byte bundle. B transfer `88cc3e05b3b8d2b9a962b0ab53a427f7` reached
UPDATED before A was replaced. Fresh paired collection
`803382b9bfdb40229d287bb12a725cba` records successful install receipts and
READY input/service states on both PCs. A doctor is healthy, CONNECTED,
PROTECTED and CONFIGURED with matching UI, agent and installed builds; peer
version query is ONLINE/IDLE at the same revision. Both sides record connection
`b4a5e311f6a7d7b535f6523c5c60835f225c4b899f0757dc20fe9f7993137352`.
B's network-acquisition timeouts precede its establishment during replacement.
No new session failure or handoff profile is present after establishment in
this initial snapshot, so real two-PC TCP observations and the physical trial
are still unverified. Previous control logs are marked incomplete; agent logs
are not. No further source, authority or timeout changes accompanied rollout.

Device verification: the user reported completion of ordinary round trips,
B lock, PIN-screen transition, A-to-B control/round trips and login/round trips.
Paired collection `c0b47135158f14b12b4106ba072acc40` retains that same g351
revision and connection on both PCs. B records five desktop-switch events from
11:21:09.3548852 through 11:21:32.1591506 UTC and four clean source exits:
capture/sender/interrupt joined, retirement clean_sent and report ok. No new
fault, session failure or reconnect follows connection establishment. Both
service lifetimes are unchanged and input/service receipts remain READY; A
doctor is healthy, CONNECTED, PROTECTED and CONFIGURED after collection.

The same collection has 12 unique matched completed ordinary handoff pairs,
all emitted before B's first desktop switch. Source grant waits range from
41384us to 214153us (median 119922us). The first receiver records 115639us of
preparation-lock overlap; its request processing is 141352us. The other
receivers process requests in 24253us to 32678us. Source TCP estimated RTT
observations range from 23223us to 84411us; minimum sampled RTT falls to 4644us.
One pair observes a 1460-byte increase in retransmitted bytes; the other eleven
observe no counter increase, and all timeout-episode differences are zero.
Socket-query costs range from observed zero to 564us. These observations do
not establish that retransmission or delayed ACK caused the grant waits.

The first ordinary round trips exhausted the existing 12-attempt window before
the lock/PIN sequence. Therefore there are no matching handoff/TCP profiles for
that later phase; its continuity is supported by the physical report, lifecycle
events and clean retirements, not by ordinary-phase latency numbers. Agent logs
are complete within the export; earlier control logs remain marked incomplete.
This trial supports continuity for this run. Remaining grant/preparation delay
and the historical heartbeat-timeout cause are still unresolved; no PIN values
or input content were collected.

## g350: Distinguish request handling from the preceding dispatch

The same generation freezes heartbeat progress at failure notification. Optional
`runtime_gc_trail.heartbeat` contains one sender and receiver attempt: sender
coordinator queue/acquire, TLS write start and terminal; receiver complete frame
read, coordinator queue/acquire and terminal. A terminal write failure is marked
before cleanup, never as sent. The last successful local completion survives a
later queued attempt. The original policy-clock sent/received observations remain
separate and cannot certify write completion or renewed lease authority.

Callbacks publish fixed atomic fields only. Each serial producer has a sequence
fence; failure snapshots retry at most three times per leg and omit a busy leg
instead of blocking or combining attempts. Notification captures by value before
cancellation can rewrite progress. The sampler logs it through the existing
eight-trail budget, with no per-heartbeat disk output, new peer frame, identity,
input content or endpoint. New connections clear heartbeat evidence after the
previous session workers join; old-peer send/receive ages no longer appear as
observations on a new connection. Policy timeouts and cleanup are unchanged.

Focused tests distinguish an 80ms coordinator wait from a 40ms write, preserve
cancel/expired/malformed and write-failure outcomes, freeze pending work before
cleanup, reject mixed/invalid evidence and verify allocation-free callbacks.
Peer, agent, productlog and residentagent tests and vet pass. These are local
protocol/telemetry checks, not evidence that the g349 timeout cause is fixed.

Paired g348 evidence `e5f5327ed3f74e9a2bea2ebfb55cc01a` separates two
latency paths. Exchange `12888f8b41a76f196979cd7ffb1112913cb28934433abefcb342c846e7c3c0b0`
records 238037us of receiver admission lock wait, all overlapping optional
preparation. In exchange `09394b5697cec50e1a03021705ef408f3ba9bf992802cc782a1bc7dfb9804174`,
the source's write-to-grant-read span is 428606us while the receiver's complete
request-read-to-grant-write span is 29875us. The source reader remains in its
read phase. These are matching per-process durations, not clock differences;
they do not identify network loss or prove one common cause.

Fresh g349 collection `63df4194a1e6dc837467b27d312f0368` has two matching
successful ordinary handoffs. Source grant waits are 134261us and 55780us;
receiver request processing is 25794us and 28623us respectively. Both services
and input health remain READY. No new fault/reconnect follows connection
stabilization at 10:24:10 UTC; earlier B network-acquisition timeouts belong
to the rollout interval. No g349 lock/PIN trial is present in this collection.

The serial frame reader previously retained no evidence about the dispatch
immediately preceding a request. Optional receiver-only `readPredecessor` now
records that frame's fixed kind and three bounded local spans: dispatch,
dispatch-end to next read-start, and next read duration. It is attached once to
the matching request profile, with no payload, input identity or wall clock.
A first frame stays unobserved. A deterministic stream test models a slow prior
dispatch while the following grant remains fast, preserving abort and EOF.
This adds evidence for the next latency investigation; it does not establish
that a prior dispatch caused either real-device sample or reduce the delay.
Input ordering, lease authority, preparation lifetime and cancellation stay
unchanged. The g349 pair was preserved while the failure evidence below was
collected; subsequent rollout verification must be recorded separately.

Local validation: handoff, peer, productlog, localapi and residentagent package
tests and vet pass. Export tests reject foreign roles, unsupported frame kinds
and out-of-bound durations, and project away unknown payload/timestamp fields.
Read-only review found no change to ordering or failure outcomes. The rollout
below verifies application separately from the pending physical trial.

Rollout verification: both PCs report g350 revision
`5d245c8bb2a57a9ea5dc6e6fdc1a2f5fb30ec3a7`. The workspace build, 85 frontend
tests, native build and update-package check pass; independent SHA-256 values
for the four distributed executables match the bundle checksums. B transfer
`cd125c03b68815905e23a31b355a595f` reached UPDATED before A was replaced.
Paired collection `6bec90c97fe2c33dcdddaab6910b4eab` records successful install
receipts and READY input/service states on both PCs. A doctor is healthy,
CONNECTED, PROTECTED and CONFIGURED with matching UI/agent/installed builds;
peer version query is ONLINE/IDLE at the same revision. Both sides record
connection `6664bf5e34cfbae071fa396618cfaef0c713f95b319e0f766dd8e8a9c71af1c9`.
B's network-acquisition timeouts precede that connection during replacement;
no session fault is recorded after its establishment in this initial snapshot.
Previous control logs are marked incomplete; agent logs are not. This is
rollout evidence only: the g350 ordinary/lock/PIN trial and the g349 timeout
cause remain unverified. No input authority or timeout policy changed.

A later paired collection `8ee609eea5622660b8541c731e9503dd` supersedes the
initial quiet g349 observation: B first triggers heartbeat timeout on connection
`e7c419e9c739d6ca3dddd91698e0adcb8476e5598c5c649f98f325aa94a1aea7`
at 10:36:12.658713 UTC; A observes remote EOF on that same connection. Further
connections also time out. Both service receipts remain READY with clean source
retirements. This is a new failure investigation, not a passed g349 lock/PIN
trial; the earlier normal handoffs cannot establish continued stability.

Read-only follow-up of the same preserved g349 collection: B has four frozen
heartbeat-timeout trails at 10:36:12.658713, 10:36:47.0598021,
10:37:27.8794062 and 10:37:59.775203 UTC. Each retains 64 consecutive samples
covering 6368643, 6370087, 6388589 and 6385295us respectively. GC pause counters
are known in every sample. Their pause counts are respectively 6, 8, 8 and 2,
all in the aggregate bucket with upper bound 100us; no higher pause bucket
increments. Maximum sample spans are 100952, 100884, 112873 and 100545us;
maximum timer lateness is 1347, 1109, 13439 and 980us. These retained intervals
do not support a multi-second GC stop as the cause of these B timeouts. They
do not exclude missing earlier evidence, OS/network stalls or an application
path blocked while the sampler continues to run. g349 has no frozen heartbeat
send/read/coordinator progress, so the original leg cannot be reconstructed
from these trails. The later g352 ICMP variation is an independent observation,
not evidence about this earlier connection. Keep the timeout cause unresolved;
do not tune GC or extend lease authority based on either observation.
Validation of this follow-up is the source-pinned trail projection and the
current histogram aggregation boundaries; no code or device state changed.

## g349: Reject wrong-mode early reports on every outcome

A focused regression reproduces a missing source cleanup fence when an early
KRR1 injection report carries an ordinary failure instead of success. Every
early report without the source summary now adds ErrRecovery and preserves the
reported error, regardless of its status. A valid source report keeps its
existing handling. This is a static protocol-boundary finding, not an observed
cause of the paired g347 failure. Generation 348's successful lock/PIN trial
was collected before applying the locally verified g349 artifact.

The same review reproduces a second ordering: after readiness, a clean final
source retirement can arrive before sourceStart is sent or while its ACK is
pending. Previously both cases became generic authority failure. Only this
input-free startup handshake now preserves the authenticated reader's completed
clean retirement as a terminal transition, never successful readiness. Native
owners must still be joined before replacement. Explicit rejected/foreign ACKs,
missing proof, cleanup failure, emergency stop and input activation retain their
failure. Full authority checks still precede this classification. Stream tests
cover both orderings and prove no input epoch or replay is introduced. This
finding is reproduced in tests and is not yet a device-trial result.

Rollout verification: both PCs now report g349 revision
`43a43496d0bd3bd4db7b4d54bd263ba841ace476`. B transfer
`c0fab239cb7b28f97a93f994c6c4a5cc` reached UPDATED before A was replaced.
Paired collection `79785aa1707a3c26591a596a168b9afe` records successful install
receipts and READY input/service states on both PCs. A doctor is healthy,
CONNECTED, PROTECTED and CONFIGURED; peer version query is ONLINE/IDLE with the
same revision. No new fault is recorded in this initial collection. The g349
physical lock/PIN trial remains pending; no source code or authority settings
changed during rollout.

## g348: Preserve source retirement before startup readiness

Paired g347 collection `fe3ca2b31a96817da2fd8b4b063f8f44` shows B accepting
the first idle source refresh at `2026-10-19T09:32:42.6799334Z`, then failing
source refresh at `09:32:43.2330284Z` during another desktop transition. B's
source-hook fault precedes A's remote EOF; both service receipts remain READY.
There is no cursor-readback failure in this trial. The old startup error path
does not retain enough detail to prove the underlying native failure.

Inspection found two startup retirement races. A source child may finish and
send its authenticated final KRR1 report before sending readiness. The service
previously decoded it only as a readiness envelope, discarded its report and
returned generic authority failure. Source bootstrap now distinguishes a full
final report from readiness, applies the existing receipt cleanup fence, retains
the source exit and original failure, and never publishes readiness for that
child. Missing, truncated, invalid or wrong-mode reports cannot certify cleanup.
The pinned worker/job still joins before the service rebinds its endpoint.

On the agent's independently authenticated pipe, a complete clean retirement
packet is terminal: it no longer requires clearing the live-channel deadline
after the service may already have closed that channel. Failed startup,
cancellation and expired startup budgets still fail. No input is replayed and
no final report or retirement packet grants input authority. Remaining startup
failures now record a fixed stage and classified native error; clean early
retirement has its own fixed event. There are no key identities or input values.

Focused stream tests cover pre-ready retirement, cleanup failure, malformed and
wrong-mode reports, and readiness followed by an independently decoded report.
These reproduce the code-level races; the recorded g347 incident still needs a
new device trial to establish whether either race caused that specific failure.

Device verification: the user reported completion of B lock, PIN-screen
transition, A-to-B control/round trips and login/round trips. Fresh paired
collection `e5f5327ed3f74e9a2bea2ebfb55cc01a` retains g348 revision
`e7c8c7798c2945838a6cae6db55354e0301c7bf0` on both PCs. B records its lock and
desktop transitions at `2026-10-19T10:12:29.0767538Z` through
`10:12:37.0961138Z`, with four clean source exits: capture/sender/interrupt
joined, retirement clean_sent and report ok. Neither side records a new fault,
session failure or reconnect in this trial. Both service lifetimes remain
unchanged with READY input/service receipts, and A doctor is healthy,
CONNECTED, PROTECTED and CONFIGURED after collection.

The collection has 34 matching completed handoff profiles per side and one
earlier incomplete profile per side at approximately 10:10 UTC. That incomplete
sample is not counted as a completed handoff. Previous UI logs are incomplete;
agent logs in this collection are not marked incomplete. The successful device
trial supports continuity for this run, not a proof of the original native
cause or removal of every latency source. No PIN values or input content are
recorded. This device-trial result belongs to g348, not the later g349 rollout.

## g347: Reauthorize one failed cursor observation without replaying movement

Paired g346 collection `ca7047624f7632d90cb1ebcebb9a81cf` records B's first
input failure at `2026-10-19T09:18:06.2785836Z`: `cursor_readback` after dispatch,
followed by `fault_injection_outcome_unknown`. Source deactivation failure
follows this observation and is not the first fault. Both services remain READY.
B's earlier lock/desktop transitions are recorded; a later desktop notification
arrives after the fault. A desktop race is plausible, but the failed GetCursorPos
native code was erased by the old wrapper, so it is not proven for that sample.

The native cursor query now preserves its original error and marks only a real
read-only GetCursorPos failure as `ErrCursorObservationUnavailable`. Cancellation,
failed movement and unclassified adapter failures do not gain that marker.
The installed input worker supplies a private in-process observation executor.
On a marked failed readback it may recheck the current desktop and agent authority
on the same windowless OS thread and read the cursor once more. The interactive
desktop binding retains its existing fixed-name selection, cleanup fence and
100ms preparation budget, within the original command context and lease.
The fixed-desktop runner cannot follow a desktop it was not allowed to select.

Only a successful second observation supplies coordinates to the existing ACK.
The movement, key/button input, placement and entry transaction are never
repeated. Reauthorization/cleanup/cancellation failure or another failed read
preserves the original observation error and the unknown post-move outcome.
No success ACK is invented, no wire schema or failure certainty changes, and no
new handle, desktop selector or authority arrives from the peer. The additional
scope/query work is included in that operation's readback timing.

Focused tests cover recovery with exactly one movement and two reads, persistent
failure, rejected authority, failed cleanup, cancellation, absent recovery scope,
unclassified errors and native error preservation. Existing unknown-outcome and
ACK-framing tests remain applicable. Real lock/PIN continuity must be checked
after rollout; this change does not claim to remove the independent cold-entry
preparation wait observed in g346.

## g346: Refresh an aging candidate on a fresh hint

The g345 trial has an expired-candidate entry taking 174.220ms at the source,
including 158.838ms receiver readiness wait. A preparation hint was acknowledged
between the preceding clean return and entry. A recent reentry candidate can be
kept by the previous 1.5-second refresh threshold, then expire during a slower
physical approach. The fixed acknowledgement does not promise lease readiness.

A fresh authenticated, rate-admitted hint may now replace a candidate aged at
least one second, half its existing lifetime. A replacement gets its own timer
only after the original child's cleanup succeeds. The two-second hint-launch
cooldown, two-second unbound lifetime, single candidate, one claim, independent
lease/bootstrap authentication and ordinary cold fallback remain unchanged.
Recent candidates are retained. No idle timer creates work and duplicates cannot
renew an existing child. This trades a possible earlier replacement within the
existing launch budget for more approach time before expiry; device benefit
still needs paired evidence. It does not address construction already overlapping
an entry. A deterministic replay covers the aging candidate, slow approach and
unchanged cooldown; native ownership/expiry tests cover the adjacent boundary.

## g340: Renew a retreated approach before its edge band

The paired g339 trial completed twelve handoffs. One receiver admission spent
107.828ms in OpenLock while an already-started preparation completed; its total
authorization was 131.007ms. This is a wait for optional construction, not evidence
that the trust check itself took that time. Preparation remains joined so entry
never bypasses native cleanup or discards useful in-flight construction.

After a real retreat and expiry of the existing 2.1-second source cooldown,
the next outward physical movement may send a fresh preparation hint before
re-entering the predictive edge band. Continuous movement previously lacked
the idle-resume exception and could start preparation too close to entry.
The single-slot queue, receiver/sender rate limits, freshness and one-claim
worker expiry remain unchanged. A full queue does not consume the renewal;
inward motion, missing history and an approach without retreat do not use it.
No timer starts preparation and no lease authority is carried by the hint.
The device latency effect remains to be measured after deployment.

## g161: Preview the approach from recent pointer positions

g160's first/idle attempts showed grants of 79–134ms with a preparation-mutex wait
(OpenLock) of 52–105ms, so a hint emitted at the last moment still overlapped the
handoff. g161 predicts the approach earlier from recent physical pointer X positions
rather than raw mouse counts, which acceleration and DPI can change. The estimate is
local and serialized with O(1) work per move: a baseline band of 192px clamped to a
quarter of the width, projected about 150ms ahead and capped at three quarters of the
width. Samples closer than 4ms are coalesced, the anchor advances no more often than every 16ms,
and the estimate resets on a sample older than 50ms, a reversed clock or direction, or
a position outside the display. The sticky approach threshold is kept until an actual
retreat beyond band plus the configured rearm (capped at width-2), so a falling speed
estimate cannot rearm the same outward approach.

No coordinates are logged or sent and there are no new wire or service changes. The
existing single-slot timestamp queue, 500ms freshness, 2s rate limit, 2s unbound
one-claim same-console lifetime, independent authorization/bootstrap and 300ms local
wait are unchanged. These are conservative tuning constants and the hardware effect is
not yet verified. Tests cover both directions, slow or raw-counts-only input,
stale/reversed/outside/duplicate samples, sticky rearm, narrow-screen reachable reset
and the existing session integration. No measured speedup is claimed; g161 real-device
cold latency, continuous jitter and PIN regression remain pending.

## g160: Near-boundary preparation hint over negotiated ALPN

When the pointer moves outward within 192px of the crossing edge, the source hook
enqueues one timestamp hint into a non-blocking single-slot queue (the band is
clamped to a quarter of the screen width). The flag is not re-armed until the
pointer retreats beyond twice the band, and the hint carries no identifiers or
geometry. Both product endpoints advertise TLS ALPN `krasis/1.prepare` with the
legacy `krasis/1` fallback, so only negotiated peers exchange it: the control
command is version 4 kind 7 with no identifiers or geometry, while ordinary lease
commands remain version 3. A sender checks local run state before writing.

The receiver accepts one hint, drops it after 500ms, enforces a 2s cooldown and a
300ms local preparation wait, and requires the existing fresh trust, role and
inbound permission check. The installed agent and service still authenticate the
existing exact path, images, SCM and pipe owner. The fixed `KRP1` local packet
carries zero authority; at most one unbound child is retained for 2s in the same
console session and claimed once, and no input transfers before a fresh normal
lease is approved. Duplicates do not extend expiry, slow/expired/missed requests
use the existing cold fallback, and a failed cleanup remains a service failure.

Existing `preparedAgeMicros`/`prepared` diagnostics are reused and the hint adds a
fixed acknowledged/missed outcome; an acknowledgement is not lease readiness.
g159's first cold handoff was about 132ms and g160's goal is only to move cold
preparation off the handoff. There is no real-device evidence yet, and no latency
improvement is claimed.

## g159: Prepare one unbound child after clean recovery

After a successful lease recovery and owned job cleanup, the installed service
may prepare one new child for the next lease. Its endpoint exists before this
preparation. The child owns only a SYSTEM-only control pipe and independent
installation checks; no agent image handle, input pipe or lease is transferred.
It expires after two seconds and can be claimed only once in the same active
console session. Expiry cannot close a claimed child. Cleanup failure stops the
service instead of authorizing another lease. Missing, expired or exited
preparation uses the normal fresh launch before any input is sent.

The approved new lease still passes agent authentication, exact child pipe-owner
checks, KRA1 service authentication and KRB2 agent-image binding. A new child
consumes at most one lease; an active input worker is never recycled. KRD4 adds
bounded preparation age to the internal diagnostic receipt. Its earlier launch
and child-connect timings describe preparation outside the current handoff;
ReadyWait remains the current lease's measured wait. External peer protocol and
CLI behavior are unchanged. Real-device latency and PIN regression are pending.

## g138: Show portable fallback after updates

The status API and desktop snapshot expose the runner's selected input backend.
Portable selection shows a persistent PIN/administrator-window setup notice
and links to installation instructions in the device update dialog. Installing
the matching protected images requires attended Windows elevation after safe
shutdown. Updating the app alone does not perform that installation.

The observation is fenced to the current session and cleared at completion.
Missing or unfamiliar values remain unknown, including older agents. It is
neither permission to inject nor proof of worker lease readiness or PIN control.
Image matching, installed-agent selection and input authorization are unchanged.

## g137: Distinguish portable protection causes

The portable session guard records one fixed cause code per runner, from the
same observation that detected protection:

- `protected_input_desktop_unavailable`: the input desktop could not be opened
  or its name could not be queried.
- `protected_input_non_default_desktop`: the queried desktop is not Default.
- `protected_input_credential_broker`: the foreground credential broker was
  positively identified.
- `protected_input_identity_unknown`: foreground process identity could not
  be established while its window was still foreground, or its PID was unknown.

These codes survive sanitized support export; no process path, window title,
credential or input content is recorded. The first cause remains stable even
if monitor and input checks race or the foreground changes before cancellation.
Later checks still inspect current state rather than caching a protection
decision. Unknown identity still stops the portable session. The installed
worker path and recovery policy are unchanged.

Older `protected_input_detected` records alone cannot distinguish these causes.
New real-device evidence is needed before attributing a disconnect to a
credential dialog or treating unknown identity as a false positive.

The g104 local Esc probe succeeded with the required desktop access mask. That
did not enable product A-to-B input: portable agents still injected at Medium
integrity and stopped sessions when a credential prompt was observed.

g107 connects the product path. After an attended elevated installer has placed
the fixed agent and input service, the UI prefers that agent only when its
SHA-256 matches the verified sibling bundle. Protected images remain pinned
through process creation. Missing, invalid or older installations retain the
portable path and its conservative protected-input guard.

Only the installed ordinary console agent can select privileged injection.
Its actual process path, token session and administrator-owned image digest
are checked. The SYSTEM service independently authenticates the kernel pipe
client and the exact installed image. Service readiness alone is not permission
to inject: the resident agent first approves the authenticated mTLS peer's
inbound lease, then creates an unpredictable binding for that exact identity.

The immutable delegate sends press, release, motion and wheel events through
the authenticated worker. Local cursor entry and return hysteresis stay in the
existing Windows adapter, including held-button suppression. A lost reply is
never replayed or sent through ordinary SendInput. Worker-owned crash recovery
replaces the ordinary crash guard's duplicate ledger for delegated presses.

While this installed path is selected, a credential prompt no longer cancels
the product connection. A worker heartbeat runs every 250 ms, bound to the
approved session context. Failure cancels the connection. Worker lifetime is
limited by certificate expiry and 55 minutes, below the one-hour protocol cap.
Matching return, lease abort or session cleanup closes the worker; stale returns
cannot close a current lease. Revocation remains enforced by resident trust
checks and context cancellation. No input payload, PIN, window text or clipboard
content is logged.

Automatic update still transports the installer without executing it. Installing
or replacing protected binaries requires the receiving user's Windows elevation
consent. Starting g107 alone does not install the service. After installation,
stop the portable agent safely while disconnected and let g107 start the matching
installed agent. A new revision requires matching installed binaries; an older
service is never silently trusted for a newer portable agent.

Focused tests use fake injection and authenticated in-memory channels; they do
not enter credentials, elevate, install a service or demonstrate remote PIN
success. Real two-PC mouse, keyboard, Esc, return and release-recovery checks
remain required, especially cursor operations while a security dialog is open.

## g108: Ordinary-agent service authentication

The receiving service still checks the ordinary agent's actual token. In the
opposite direction, the ordinary agent no longer reads the SYSTEM service's
token or requests process synchronization access. B's earlier Deskflow token
comparison reported access denied from ordinary privilege; product bootstrap
must not assume that cross-account token query is available.

The service client reads the named pipe's kernel server PID and requires that
PID to be the running fixed own-process LocalSystem service. It verifies SCM
configuration and its administrator-owned DACL, the fixed quoted image command,
session 0, actual process image path, expected image digest and protected file
ownership. A retained limited-query process handle checks GetExitCodeProcess,
without PID lookup on subsequent requests. The pinned service itself checks
SYSTEM/System integrity and restricted/AppContainer state before readiness.
No service/process/token ACL or Windows security policy is changed.

References: [process access rights](https://learn.microsoft.com/en-us/windows/win32/procthread/process-security-and-access-rights)
and [service access rights](https://learn.microsoft.com/en-us/windows/win32/services/service-security-and-access-rights).

## g139: Bounded startup diagnostics

The matched installed service and console child return a fixed 40-byte KRD2
readiness envelope carrying eight bounded duration fields and a presence mask.
The agent records validated detail only in its active installed receiver
handoff profile. It accepts legacy eight-byte KRD1 readiness with no startup
detail. Old readers do not accept KRD2; deployment still requires matched
protected binaries and the existing image/installation checks.

The envelope is diagnostic data after process/image authentication and desktop
readiness, not an authorization claim. Malformed readiness retains protocol
failure handling; invalid numeric diagnostics are consumed and discarded.
Input requests, ACKs, bootstrap lease metadata, pressed-state recovery,
authority checks, worker lifetime and service backoff are unchanged.
See the [startup spans and trial](../experiments/handoff-profile.md).

## g140: Attended protected input refresh in the app lifecycle

After an authorized peer update or idle local agent replacement, startup checks
the fixed protected installation before launching the new agent. A verified
installed agent with a different digest triggers the matching bundled embedded
installer through Windows `runas`. Initial installation requires the local
app button. A matching image with an unready service, or an unverified existing
installation, does not trigger automatic repair. The ordinary UI never gains
privileged input or accepts executable paths from renderer/peer arguments.

The app verifies bundled image checksums and clean VCS revisions, pins files
against writes/replacement across consent, waits for a terminal installer exit,
and independently verifies the installed agent and service readiness. This is
integrity verification for an attended development build, not publisher trust.
Windows administrator consent is still required; no signing key, certificate,
security policy or unattended privileged update authority is introduced.

The local install/refresh button serializes with connection recovery and peer
update application, disconnects input, stops the exact idle agent through the
existing instance-bound API and waits for its single-instance lease to end.
After terminal success/cancellation/failure it starts a verified matching agent
and requests reconnection only to the saved still-trusted fingerprint. A pending
installer outcome fences further installation and agent launch. Transaction
recovery remains owned by the installer; no journal is deleted by the UI.
Cancellation/failure never repeats the prompt through polling or recovery.

## g210: Refresh an existing installation on a new local app launch

The native lifecycle preflights the bundled images and authenticated agent
metadata once at launch. An older agent, or a matching agent with an existing
protected installation requiring an update, enters the same serialized local
maintenance transaction as the button: remember the uniquely trusted peer,
disconnect safely, wait for the exact agent's ownership to end, run the bundled
installer once when required, and launch the current agent. Reconnect rechecks
the saved alias and fingerprint. Initial optional installation, pairing, newer
or incompatible agents and unverified bundles are not automatic maintenance.

Administrator consent is retained. Terminal cancellation/failure restores
ordinary input without repeating consent; a pending installer fences restart
and reconnect. Renderer polling and automatic recovery do not invoke this
launch-only transaction. Tests cover connected old/same-version agents,
consent cancellation, failure, pending ownership, trust change and cancellation
of reconnect. Two-device update/consent behavior requires an attended trial.

Opening a verified newer local EXE while the old UI remains open now requests
a safe disconnect before the existing agent-side release claim and UI handoff.
The replacement arguments carry the saved peer fingerprint; both build and
current trust are rechecked before reconnect. A failed launch releases the
claim and restores only that identity. Pairing/other native operations wait,
and terminal handoff errors stop the request rather than repeating disconnects.
Unattended public release checks remain idle-only. The first upgrade from an
older UI that lacks this behavior still uses that UI's idle-only handoff;
subsequent launches from g210 use the explicit replacement transaction.

The native UI publishes bounded installation-state codes independently of the
selected session input backend. A ready installation is not proof of a working
PIN session. Local tests cover ownership, cancellation, pending results, image
pins and reconnect identity; real two-device consent/update/PIN behavior remains
to be checked on the final g141 bundle. g141 also observes the installer's
existing exclusive transaction lock without creating or deleting it, fencing
installation and agent startup after reopening an app during setup.

## g173: Cursor entry follows the selected protected backend

The g172 operator reports working Esc/click in a B PIN dialog but a disconnect
after returning to A and entering B again while the dialog remains open. In the
2026-10-05 exports (A 12:20:50Z, B 12:20:47Z), exact revision
`a355d82b998e6f7b21e39270c96c6a03c78c0491` has four B entry injection failures
with outcome unknown and four control-dispatch reconnects. A has four remote EOF
reconnects. The diagnostics identify the entry stage, not the failing native
cursor call. Source inspection finds ordinary GetCursorPos/SetCursorPos still
used by the protected adapter's entry path.

g173 routes cursor snapshots, entry writes, verification and rollback through
the selected lease-bound worker under its existing desktop scope. A lost write
ACK retains an unverified pending transaction; an explicitly not-applied write
clears it. Backend/capability errors never fall back to ordinary cursor APIs.
Relative motion returns its position in the same ACK for return tracking.
Portable input keeps its local cursor APIs. The native worker port does not
need a separate combined method: its server performs move and snapshot in one
scope without another IPC request.

Agent and installed worker images must match through the existing attended
refresh lifecycle. No installer, ACL, certificate, policy or consent behavior
changes. Hosted regression checks cover delegation, repeated entry/rollback,
lost ACK certainty, binding, bounds, cancellation and single-roundtrip motion.
The operator reported success after the requested PIN-open B-A-B g173 trial.
The matching exports contain no post-connect entry failure or reconnect in
their short observation windows. See the [g173 trial observations](../experiments/g173-pin-reentry-observations.md)
for the evidence boundary and remaining transition-delay work.

## g175: Prepared worker selection evidence

The service reports a bounded candidate selection code in the optional startup
diagnostic. It preserves the existing claim, expiry, cleanup and cold-launch
fallback policy; a distinct atomic expired marker provides a reason without
reading disposed native handles. KRD5 carries the service decision after
verified readiness, with legacy receipts still readable and matched installed
images required. Child timings cannot replace the selection code. No peer or
input ACK protocol changes. See the [selection diagnostic contract](../experiments/prepared-worker-selection.md).

## g176: Cursor transaction failure stages

Entry and rollback failures now export a fixed operation-specific stage in
their existing injection receipt. The wrapper preserves original error chains
and unknown input outcomes; it does not replay input, change recovery or select
another backend. Stage validation applies to local and peer diagnostics without
exporting cursor positions or native error text. See the [stage contract](../experiments/cursor-transaction-failure-stages.md).

## g177: Recover cursor before retiring its worker

Receiver entry-failure and prepared-abort cleanup now defer matching return
disarm until runtime release and cursor rollback finish. Installed disarm also
closes the cursor backend; early retirement prevented rollback inspection.
Bounded cancellation-independent cleanup, lease matching and error aggregation
remain intact, with unconditional retirement on failure. See the [cleanup lifetime correction](../experiments/cursor-rollback-before-retirement.md).

## g178: Bounded worker apply decomposition

Tracked installed receiver inputs can request two worker-local duration parts
within the existing input scope: application and cursor snapshot. A bounded
diagnostic flag/ACK extension carries only numeric timing, with original worker
timings retained and legacy traffic unchanged. Measurements do not alter input
order, authority, cursor outcomes or recovery. See the [split measurement contract](../experiments/worker-apply-split.md).

## Interrupted image replacement recovery

After a clean service stop, replacing the active image does not replace its
last-run receipt. Rollback selects the stopped generation from a clean protected
service record and independently verified active/retired/backup image pair.
Retired or backup selection additionally requires a valid protected transaction
journal whose previous or target image pair matches. Unknown, starting, ready,
failed or unrelated receipts cannot authorize restoration. SCM stop rechecks
state, process identity and the clean record before any file restoration.

## Service startup after reboot

Successful installation enables SCM automatic start only after the new embedded
service reaches durable commit. Legacy manual-start configuration remains valid
for migration and rollback; ordinary users retain query-only service permissions.
Service startup verifies the protected journal and pinned image pair before
running input. Boot accepts a journal-free installation, a committed target, or
a restored previous image in rollback-start/commit. An uncommitted install-start
target additionally requires the installer's fixed SCM argument. Other phases,
unexplained staging artifacts and malformed journals refuse startup. A committed
cleanly stopped target can regain readiness during installer recovery. Agent
startup briefly waits for an already-starting service without starting or
repairing it. Physical reboot and PIN checks remain separate device verification.

## Attended service recovery without reboot

The explicit recovery button uses the verified embedded installer `--repair`
action after the existing lifecycle has paused the connection and confirmed the
ordinary agent's exit. Before any service restart, the installer saves an
immutable request-scoped sanitized diagnostic snapshot; a save failure stops
recovery. Startup and renderer polling do not invoke this action.
From g648 the native Windows lifecycle can also initiate the same attended
repair after confirming a stopped service and rechecking session identity.
Windows consent still applies. The lifecycle spaces attempts at least a minute
apart and never automatically repeats cancelled, failed or pending consent
in the same workspace process.

Under the installer transaction lock, a failed stopped service may be started
once only when no journal remains, the active protected image pair and SCM
configuration verify, and the failed record's PID has exited. A live or reused
PID, access-denied query, missing/mismatched record, or unresolved transaction
refuses this recovery. The verified service must publish readiness, then stop
with its own clean receipt and confirmed kernel process exit before the normal
installation transaction can replace files. Failure at any step stops the
attempt and retains the operation and available Win32 cause in the receipt.
No failed record is relabeled clean by the installer. The lifecycle restores
the agent and reconnects only the same trusted peer under its existing rules.

## Planned lease retirement

Ten seconds before the immutable worker lease deadline, a native session task
requests an exact session/epoch/lease return. Runtime serialization releases held
inputs and sends the normal peer revoke before closing the worker channel. The
transport connection remains available for a fresh boundary grant. Release or
revoke failures still fault; expired operations and authority failures are never
replayed or renewed. Device verification remains pending.

Source relative frames share the worker's +/-32767 delta bound. Pending moves
coalesce only within that bound; larger individual moves are split with total
movement and button ordering preserved. Admission reserves the complete split
or takes the existing overflow safety path.

## Ignored injected source-hook input

The source hook excludes injected keyboard input and Krasis/self-test tagged
mouse input from physical capture. When its passive cursor shield is not visible,
ignored keyboard and tagged non-wheel mouse callbacks only invalidate pending
presentation, retain cleanup failures, and update the mouse position snapshot.
They do not query desktop activity or acquire the physical routing gate. No
input is captured, suppressed or authorized by this early pass-through. Visible
shield restoration still checks its active desktop before native window work.
Actual physical events keep their existing desktop/authority checks. Wheels
keep the previous window-ownership suppression and synthesized touchpad path.
The authenticated injection worker still checks every request independently.

Preparation's disconnected-peer watcher uses an independently canceled read
context on native pipes. After unbound construction finishes, disarm its peer
failure callback, cancel that exact pending read, and join it before sending the
receipt. Native overlapped context cancellation calls CancelIoEx with its exact
OVERLAPPED, not all duplex operations. Join the cancellation callback before
unpinning its buffer/event; an already-completed successful kernel operation
keeps its actual bytes/result. Generic streams retain deadline interruption.
Preparation/input deadlines, warm-child lifetime and lease authority are unchanged.

## Native movement notification policy (g521)

Ordinary relative moves use `MOUSEEVENTF_MOVE` without `MOVE_NOCOALESCE`.
Windows may merge `WM_MOUSEMOVE` notifications for a busy destination application,
as with its default mouse handling. This does not combine the relative deltas
submitted to SendInput: each accepted command still submits once, in order, and
the worker/resident reads the actual cursor for return tracking. Authority,
desktop admission, discrete input, uncertain outcomes and exact retirement keep
their existing contracts. This is distinct from merging peer input frames.

Self-test and wheel-surface diagnostic nudges retain NOCOALESCE because they
need to observe both halves of their tagged movement pair. Applications relying
on every intermediate WM_MOUSEMOVE notification may observe fewer notifications;
cursor/drag/menu compatibility and latency improvement require attended trials.
The g520 182.252ms child-handler/69.919ms SendInput sample motivates removing this
forced notification pressure, but does not prove it caused either duration.
Native-call wall time also includes Windows/hook and caller resumption waits.

References: [MOUSEINPUT](https://learn.microsoft.com/en-us/windows/win32/api/winuser/ns-winuser-mouseinput),
[LowLevelMouseProc](https://learn.microsoft.com/en-us/windows/win32/winmsg/lowlevelmouseproc).

## g524 confirmed source retirement and endpoint reacquisition

An authenticated clean source retirement can precede the service's final report
and endpoint republication. After that exact proof and successful client handle
cleanup, an inactive source with no physical held inputs may reacquire the fixed
source endpoint within one 10-second budget. Only pre-lease pipe-open missing,
busy and per-attempt timeout errors receive capped cancellable backoff. The first
connection and all active input/query deadlines retain their existing bounds.
Every new connection still performs full service authentication; no lease or
input command is replayed. Unknown/denied authentication, emergency, cleanup
failure and cancellation cannot arm or consume this retry policy. Late successful
opens are closed on cancellation. Diagnostics distinguish rebind wait/readiness.

## g525 matching source activation IPC observations

Source activation ACKs may carry one optional 48-byte suffix, flagged by the
otherwise unused activation pressed-evidence byte (0x80). The original 64-byte
header and suffix are submitted in one write under the same owner proof, gate,
sequence and deadline. All other frames remain 64 bytes. New readers accept
legacy ACKs; old readers reject the extension, so installed worker/app revision
matching remains mandatory. A truncated suffix fails framing; zero/reversed
clocks discard diagnostics only and cannot change an authenticated outcome.

Six same-PC QPC observations cover command read, read-side owner admission,
dispatcher entry, activation execution return, reply gate admission and write
entry. The app adds request-write entry, decoded-reply receipt and caller
resumption, producing eight adjacent spans in the matching capture profile.
The write-entry/decoded-receipt span includes native write, local transport,
decoding and reader scheduling; it is not a pure kernel write-duration metric.
No cross-device clocks are subtracted and raw QPC values are not exported.

The serial reader still waits for each native command's completion before
reading another command. A single buffered completion slot lets the dispatcher
publish that completion without a second rendezvous with the reader's scheduler.
There is still at most one outstanding command; heartbeat ordering, authority,
epoch fencing, uncertain-write no-replay and exact retirement are unchanged.

## g526 dedicated source-input thread scheduling

The three already locked source OS threads (low-level hooks, Raw Input and
wheel-capture window) apply a best-effort NORMAL -> ABOVE_NORMAL (+1) thread
priority hint at startup. These event-driven owners share CPU-saturated desktops
with ordinary computational work; unlike general interchangeable Go threads,
their role remains input handling for the full OS-thread lifetime. The Go Windows
runtime disables dynamic process boosts, so no GUI/I/O boost is assumed here.

Only an observed NORMAL priority is changed. Explicitly lower/higher priorities,
failed lookup and failed native set preserve existing behavior. The hint is not
an input authority or readiness/retirement check and introduces no recovery error.
The existing outer LockOSThread is held until goroutine exit, so Windows retires
the elevated OS thread rather than returning it to the Go worker pool. Process
priority, CPU affinity, other workloads, deadlines and focus proof are unchanged.

This mitigates ready-thread competition, not blocked native calls. Reduction of
the g525 808.306ms capture tail needs an attended CPU-pressure comparison.
Policy follows [Windows input-thread scheduling guidance](https://learn.microsoft.com/en-us/windows/win32/procthread/scheduling-priorities).

## Adaptive desktop motion after a stalled Windows submission

In a g676 paired run, 36 of 403 profiled receiver dispatches took at least
100 ms. The longest spent 228.27 ms of 229.98 ms inside the synchronous
SendInput call. This locates the blocking dependency but does not distinguish
hook processing, OS work and caller rescheduling.

The installed native command owner makes a limited exception to the g521
relative submission policy. After a successful unpressed move takes at least
50 ms, subsequent move-with-readback commands can use GetCursorPos plus one
SetCursorPos for ten seconds on the verified Default desktop. These initial
thresholds limit exposure to changed pointer acceleration. A pixel delta can
feel different from Windows relative motion, especially at non-default speeds.
The old path remains for held inputs, physical mouse buttons, confined cursors,
other desktops and unsuccessful preflight reads. The worker never retries a
write. It keeps the same authority checks, pressed ledger, ordered ACK and
actual position readback. No synthetic SendInput measurement is recorded.

Compare receiver dispatch histograms and worker apply duration across all
moves, including moves without a submission sample. Check screen return,
pointer speed, drag, confinement and ordinary desktop applications on a real
Windows host. Reverting the installed worker's port selection to NewInjectionPort
restores relative injection without changing the protocol or saved state.

### First movement after entry

In a g677 sample, three of twelve first dispatches took 128–153 ms, while
only two of 832 subsequent dispatches exceeded 100 ms. The first synchronous
submission can hold up queued motion despite a verified edge placement.
The installed Default desktop worker now enables the same guarded pixel path
for 500 ms after an exact entry readback. Once used, this window lasts until
150 ms after the last successful direct move to avoid changing acceleration
mid-gesture. The independent ten-second stall policy remains intact. No delta
is discarded or replayed. These timings describe dispatch, not visible frames.
