# Workspace v1 transition

Status — experimental. Desktop migration remains staging only. A separate
two-endpoint integration path exercises the proposed 1.0 contracts. No
production listener, installer cutover or release is enabled.

## What runs today

Desktop Diagnostics exposes a read-only migration check with counts only.

The authenticated [migration API](../agent/management-contract.md#workspace-migration-preview)
and [CLI](../cli/command-contract.md#workspace-migration-preview) join saved peer
profiles, display hints, shortcuts, groups and workspace preferences by pairing
fingerprint. The legacy trust snapshot is locked. Preferences are read separately.
A concurrent edit can obsolete the preview. Recheck immediately before review.

The separate protected `workspace-v1-staged.json` file contains local metadata,
including addresses and fingerprints. Keep it private. The 2 MiB limit includes
the previous 16 receipts and the current operation. A rollback drops the proposal.
The original settings remain authoritative throughout. No private keys are copied.

The import preserves revoked identities, leaves displays unconfirmed and creates
zero grants. ALL remains a directory. Ambiguous routes in named spaces block staging.
Seed IDs derive from the pairing anchor on initial import. A shared roster and
physical display confirmation are required before any peer can use a route.

## Offline route comparison (g645)

A desktop check compares each configured, non-revoked peer independently. For an enabled automatic layout it also checks the alternatives returned by the legacy router for each possible connected peer. The count therefore includes repeated destinations in different contexts. Other directory entries never become implicit switching targets.

Each comparison constructs a temporary document with the corresponding imported display hints, no endpoints and no grants. Only the disposable display copies are marked confirmed for geometric resolution. Validation failures and unreadable or incompatible layouts count as unavailable checks. The proposal, its digest and staged data remain unchanged.

For each valid route the checker compares the target, opposite edge, rearm distance and mapped entry coordinate at half-percent steps, including both corners. A route counts at most once as a mismatch. This samples normalized positions and cannot certify every pixel, hardware boundary, remote setting or input permission. Live input keeps using the legacy router regardless of the outcome.

## Two-endpoint cutover rehearsal

`residentagent.Operations.RunWorkspacePair` is an internal entry point for
isolated integrations. The caller supplies a dedicated connection, local
review, matching operation ID, staged revision, physical display IDs and
explicit directional permissions. It takes ownership of the connection.
Neither the production CLI nor a peer can start this path. Use disposable profiles.

1. Re-read the staged plan and current import. Require a live pairing and
   a fresh pinned TLS connection negotiating `krasis/2`. Derive shared IDs
   from role public keys. Compare the normalized pair, including both
   routes, physical displays and grants. Device labels, local endpoints,
   per-host revisions and renewable leaf certificates stay local.
2. Compare the operation, source and review digest before writing a
   protected `workspace-v1-pair.json` record. Serialize by a separate file
   lock. Record prepare and commit with atomic file replacement and require
   a matching remote decision before opening input. The staging rollback
   cannot discard the plan while a pair record is in use.
3. Reserve a strictly increasing term before input. One connection carries
   one physical direction. The receiver checks current inbound permission,
   binding, sequence and lease. It persists successful release before its
   acknowledgement. A sender missing that acknowledgement needs another
   authenticated prepare. An unclean receiver remains blocked.
4. A separate object run requires local agreement on the type, hash, size,
   ID and verified prefix. The integration accepts text, PNG, DIB and file
   data. Each side supplies its own checkpoint for resume. Staging and
   publication belong to the caller. Publication follows readback verification.
5. After clean release, matching withdrawal requests retire the operation
   and restore legacy connection admission in this build. Preserve the
   term floor. A fresh operation needs a newer staging revision. No old
   binary is made aware of this fence. Never run both agents concurrently.

Run `go test ./internal/residentagent -run '^TestPair(Cutover|Transfer|ReceiverCrash)$'`.
The tests use temporary paired identities, in-memory connections with real
TLS, a recording input port and temporary files. The crash test exits a
subprocess after recording receiver ownership. It verifies refusal to
resume without proof of release.

Outstanding gates include the native approval and display selection UI,
physical clipboard delivery, real-device latency under concurrent load,
installer integration for retained files, durable recovery after an uncertain
OS release, and real installer downgrade and crash drills. A committed
record alone never proves a live desktop session.

## 1.1 shared layout history

The isolated two-endpoint runner accepts a local `PairRun.Layout` change
on a dedicated pinned connection. The initial committed pair document is
revision 1. Its active geometry is always the newest snapshot. Each edit
or restore archives the preceding geometry in the same protected atomic
write as the new document and receipt. Up to 16 earlier layouts survive.
This is separate from the staging receipts. No history entry holds grants,
pairing keys, clipboard data or prior display confirmation flags.

Both users must select the same operation, expected topology revision and
either a canonical two-display route or an earlier revision. The agent
checks the live trust snapshot and local review before accepting the
change. Each endpoint reconstructs both routes from its own history and
keeps current permissions. The peers compare the request and both document
digests before persisting a pending decision, then exchange prepared and
committed acknowledgements. These phases require two supporting agents.
A layout operation cannot run alongside input or a transfer.

A pending decision prevents input, transfers, competing edits and withdrawal.
After an interrupted commit, retry the same request on both hosts using
the pending or last committed change. A peer that already committed only
replays the receipt. The runner does not automatically schedule this retry.
If only one prepare was written, the other host needs the original reviewed
request. No timestamp or majority vote overrides a missing decision.
Undo selects the previous layout as a new revision. A successful bilateral
withdrawal discards history and leaves a 1.0-readable retirement record.
Do not downgrade while an extended journal is active.

Run `go test ./internal/residentagent -run '^TestPairLayout'` to exercise
restoration, agreement failure, authority changes, bounded retention and
process exit after one commit. The CLI exposes read-only inspection. There
is no desktop restore action or live screen discovery in this rehearsal.

## 1.2 device replacement rehearsal

The opt-in runner supports replacing one role key while keeping the
logical device ID, display mapping, routes and bounded layout history.
A renewed leaf for the same public key is not a new device. Existing
1.0 and 1.1 pairs keep the original digest until replacement is used.

1. Before retiring the old key, review the proposed identity, previous
   permissions, new generation and operation with `PreviewReplacement`.
   If the old key is available, `SignReplacement` signs the reviewed
   transition on the outgoing device. For a lost key, select recovery
   explicitly. A failed signature never switches to lost-key mode.
2. Complete ordinary mutual pairing first. The surviving PC must revoke
   the previous peer and pin the new certificate. Both participants
   separately confirm the same decision. No signature or peer message
   supplies the local confirmation. Existing OS and trust-store controls
   remain independent prerequisites.
3. For a new profile, stage the local import and explicitly request
   `FreshReplacement` on both sides. The surviving host sends a bounded
   baseline over the pinned channel. This contains pair geometry, public
   identity references, previous permissions for comparison, layout history
   and the release floor. Local plans, endpoint addresses and private keys
   stay on their hosts. The baseline cannot start input. A retained profile
   uses its protected journal instead.
4. The replacement decision consumes a revision and removes the old grants.
   The retired certificate and role identifiers remain reserved. A separate
   `GrantOnly` revision specifies each input, text, image and file direction.
   The two participants must approve the new decision before use.
5. On interrupted commit, repeat the reviewed decision with both local
   approvals. Once both prepares are stored, retry without fresh seeding.
   Mismatched or pending decisions block normal sessions. Restoring older
   geometry cannot restore keys or permissions. Correct a mistaken replacement
   with another new key and a higher generation. A rotated journal requires
   a replacement-aware reader. Never restore a pre-rotation backup over it.

The approval API is internal. No desktop workflow for selecting a replacement,
moving the continuity proof or confirming a recovery is enabled. A retained
peer must be available. The tests use disposable identities and paired TLS
channels. Run `go test ./internal/residentagent -run '^TestPairReplacement'`.

## 1.3 split-edge rehearsal

The isolated runner can select one of 2–16 direct peers on one exterior
edge. Start with each outbound pair's original route using
`Document.SplitSegment`. Keep the primary pair committed. Edit a copy with
`Split.Edit`, then confirm its digest independently on the source and
selected receiver. The draft includes physical display snapshots, paired
route digests and the revision. Never derive approval from a received hash.

Source intervals are inclusive, measured from the top or left, within
2–98 percent and at least five percentage points wide. Both percentage
overlap and rounded pixel overlap block review. Gaps stay local.
Coordinates use the visible desktop after scaling and rotation. A changed
snapshot, ambiguous match or internal seam blocks that path until reviewed.

`SplitRun.SelectSplitPeer` selects before dialing. Each crossing checks
the direct pair's input grant and exchanges the approved digest over
the isolated channel. The receiver resolves the offset independently and
calls its entry hook only after lease admission. The pair journal retains
the highest split revision and digest and fences outstanding releases.
This is one active peer at a time, without relay or group-wide consensus.

To roll back, finish the release and run the original pair without the
overlay. Never redirect an unapproved crossing to the primary. A peer
without split support needs this explicit single-target path. A changed
roster requires fresh review. Secondary routes with a replacement plan
remain blocked. The runner supplies approval, current snapshots and entry
hooks. Desktop activation and physical replug validation remain pending.

## 1.4 physical-source handoff rehearsal

In the isolated runner, use `PairRun.Handoff` with one independently
approved workspace document per endpoint. Confirm `Document.HandoffDigest`
locally. Use a newer revision when switching from a split draft, since
both overlays share the journal's revision, digest and outstanding peer.
Reconfirm changed device pins. Preserve the primary pair for rollback.

A owns the event stream for the entire walk. The supervisor supplies
ordered input and confirmed route events, a live policy/display check,
a direct dialer and a destination entry hook. No peer may request
forwarding. The first route starts on A. Every subsequent route starts
on the last arrival display. The next target must have a direct pairing
and an input grant from A even if B has permission to control C.

1. On a crossing or stream close, B calls `WorkspaceReceiver.Stop` and
   persists release before replying over the pinned channel. A checks
   the full binding, records release and retires that stream.
2. A return to A ends the walk. Otherwise A checks the next direct
   grant and opens a fresh pinned channel. The peers compare the route,
   source, direct pair digest and topology, independently map the
   coordinate, and agree on the higher durable term floor.
3. C reserves a new lease and acknowledges entry before receiving
   actions. Held keys and mouse buttons from B stay suppressed through
   their physical release. A fresh press works normally.
4. A refused entry ends the run. A positive cleanup response allows
   rollback. A lost release acknowledgement blocks further control
   until a fresh matching prepare with that peer confirms cleanup.
   Never discard an outstanding journal. After a clean stop, omit the
   overlay to use the saved single-target pair.

Run `go test ./internal/workspacev1 ./internal/residentagent -run TestHandoff`.
The three-agent rehearsal uses temporary identities, pinned TLS over
in-memory connections, ordered simulated crossings and recording input
ports. The desktop does not yet produce these events or expose review
controls. Physical key release, pointer placement and docking changes
still require native three-host trials.

## 1.5 candidate preparation rehearsal

The internal source runner defaults to the 1.4 path. With
`HandoffRun.PrepareCandidates` enabled, an ordered `HandoffEvent.Candidates`
list replaces the current hints. An empty list cancels them. Submit at most
two routes from the arrival display to distinct, directly authorized peers.
The dialer must support concurrent calls and respect context cancellation.
`Prepared` is an optional nonblocking TLS readiness notification only.

Reservations live in memory for 750 ms from preparation, including the dial.
Local identity lookups are serialized. Each candidate can complete a pinned
TLS handshake while the current owner continues receiving input. No candidate
gets a handoff decision, journal reservation, entry or input in this phase.
A speculative connection does occupy a receiving runner until closed.

After the previous receiver confirms release, the coordinator retires the
previous binding and discards every competing reservation under one lock.
Only a matching, unexpired choice from that binding can survive. An unavailable
candidate uses the ordinary dial path. A higher peer term requires a new
binding. Recheck the stage, trust and display policy before activation.
An expired commit cannot start input. A lost release still blocks control.

Cancel the runner on suspend or invalidation. Reject obsolete revisions
through the live check and start a new reviewed run. To roll back, cancel
hints and stop cleanly, then leave preparation disabled. No reservations
survive restart or require a storage migration.

Run `go test ./internal/workspacev1 ./internal/residentagent -run TestCandidate -count=1 -v`.
The four-agent experiment alternates 20 cold and 20 prepared crossings
with pinned TLS over in-memory connections. It measures the crossing event
to the first recorded key press, excluding initial connection and warmup.
Keep preparation opt-in until equivalent physical Wi-Fi loads demonstrate
at least a 20% p95 reduction with zero input on unselected devices.

## 1.6 prepared input context experiment

Status — retired from normal runs in 1.17. Only the comparative test
harness can request early preparation, independently on each endpoint.
The ordinary runner builds the codec after commit. No setting, wire
negotiation, journal field or frame size changes.

The sender prepares a read-only codec per authenticated candidate.
If the reservation expires or the term floor changes, discard the old
codec and prepare against the final binding before sending prepare.
The receiver learns the selected binding only in the existing prepare
frame. It checks local policy and prepares its own codec before ready.
Unselected peers receive no binding. There is no candidate input queue.

After commit, compare the complete binding and the authenticated peer's
role and certificate fingerprint. The 16-byte discriminator inside the
38-byte payload is insufficient for admission. Each start still requires
a fresh sequence stream, current direct grant, matching commit, valid
term and confirmed route. Reject a mismatch without trying a different
codec. Input before commit or from a previous epoch must never be replayed.

Run the isolated timing experiment separately from race instrumentation:

```sh
go test -tags krasis_latency ./internal/residentagent -run '^TestInputContextLatency$' -v -count=3
```

Each trial alternates 200 samples per mode after four warmups per mode.
The historical measurements below started at the last policy check.
Since 1.17 the timer starts immediately after the coordinator commits
and ends at the receiver's first recorded press. The test includes both journal reservations, pinned TLS over an
in-memory connection, and entry acknowledgement. It excludes dialing,
edge prediction, physical input capture and OS injection. Candidate
selection and mixed settings are covered separately by `TestCandidateHandoff`.

| Trial | 1.5 p99 (ms) | Prepared p99 (ms) | Reduction |
| --- | ---: | ---: | ---: |
| 1 | 2.000 | 1.873 | 6.3% |
| 2 | 55.060 | 50.338 | 8.6% |
| 3 | 2.294 | 2.074 | 9.6% |

The local results vary substantially. None reached the 10% p99 gate.
Keep the experiment disabled pending repeatable evidence and zero stale
input acceptance. These timings do not establish native desktop latency.

## 1.7 verified file resume after receiver replacement

The isolated pair runner supports a single retained file through
`PairTransfer.File`. Both endpoints must select this mode. The new
`review-file-v1` phase must match before either opens a retained job.
Older peers keep the ordinary same-key transfer contract. Never convert
a legacy checkpoint or silently restart an offer against a different key.

1. Both local reviews specify the same offer ID, leaf name, byte count,
   SHA-256 and absolute deadline. The receiver selects its Downloads
   directory locally. The sender snapshots the source in private storage.
   The locked runner stores separate `workspace-v1-send-<id>.json` and
   `workspace-v1-receive-<id>.json` records under the protected launch
   directory. They contain file metadata, identity pins and the original
   workspace, grant revision and key generation. Keep these records private.
2. At each 1 MiB boundary and the final short block, sync and read back
   the receiving file. Compare cumulative hashes on the pinned channel
   before atomically advancing the receiver checkpoint. On restart, use
   `peerupdate.ReviewWorkspaceFile` to inspect the saved offer, then
   set `Restore` on both endpoints. The sender rechecks its private copy.
   The receiver discards any unconfirmed tail. Both hash the actual prefix
   and agree on its extent, original evidence and content before sending
   the remaining bytes.
3. For a replacement, first complete the 1.2 identity review and a newer
   directional file grant. Both local decisions must explicitly confirm
   the offer ID, previous pin, new pin and new grant revision. The original
   evidence remains fixed. A second receiver rotation, sender change,
   different workspace, expired or extended deadline, or altered content
   blocks resume. Without approval, retain only the original same-key
   path where still valid, or review a new offer.
4. Verify the entire staged file before atomic no-replace publication
   under Krasis Received. If the stored response is lost, recheck the
   published file and acknowledge it without publishing twice. Successful
   acknowledgement removes the sender copy and record.

Run `go test -race ./internal/residentagent -run '^TestWorkspaceFile'`.
These tests use retained temporary profiles, real file I/O and pinned
TLS over in-memory connections. They exercise interruption, one approved
replacement, denied changes, corruption, collisions and lost receipts.
The caller still owns cancellation, expired artifact cleanup and native
review. No live desktop queue or production listener enables this mode.

## 1.8 joint workspace selection rehearsal

The isolated runner can move from A–B to A–C while keeping A as the
coordinator. Start with a committed pair and a reviewed catalog containing
the current and destination spaces. The initial active pair must match the
saved layout and grants. Each participant approves the same shared view
rooted at A, target and increasing attempt number. This does not require
groups in the desktop UI.

1. `Operations.SelectWorkspace` requests normal release from a local
   sending session. A missing release blocks the switch. Other busy sessions
   must finish or be explicitly stopped. Independent jobs drain before
   the membership vote. New input and data sessions are excluded during
   the decision.
2. The coordinator persists `prepared` and contacts the union of both
   rosters. Each `Operations.AcceptSelection` request uses fresh pinned
   TLS. A vote binds the coordinator, participant, next revision and digest
   of the reviewed change. The participant records its preparation before
   replying. Missing or conflicting votes cannot authorize a commit.
3. After unanimous preparation, check the next document with
   `Document.Select` and `Coordinator.Apply`. Persist `commit` before
   distributing it. Each participant persists `applied` before acknowledging.
   A remains blocked until all acknowledgements arrive. An excluded member
   retains the decision for recovery but cannot start a data session.
4. A new data run supplies the current view's `HandoffDigest` as
   `PairRun.Scope`. Both ends compare that scope and the projected pair.
   Only direct coordinator links with confirmed routes and permissions
   bounded by the local pair review may run. An outstanding release can
   only be reconciled with the recorded peer.

The optional `selection` record in the protected pair journal includes
the original view, target, attempt, digest, phase and last data peer.
Do not export it or delete it to bypass a pending decision. Reload the
record after interruption and repeat the same review. Before commitment,
the coordinator may instead persist `abort` and deliver cancellation to
the full union. `cancelled` retains the original revision. After commitment,
finish delivery first. To return, select the previous space with a new
attempt and higher revision. There is no timeout-based rollback or election.

Run `go test -race ./internal/residentagent -run '^TestWorkspaceSelection'`.
Tests include a subprocess that exits after one of the two participants
applies the decision, followed by journal recovery and replay. These are
temporary profiles, local TLS pipes and recording input ports. Selection
uses direct links only. See the 1.16 restrictions below for selected input.
Pair layout edits, withdrawal, automatic recovery scheduling and coordinator
replacement remain outside this rehearsal.

## 1.9 unanimous leader recovery rehearsal

`Operations.RunWorkspaceRecovery` retries an explicitly reviewed candidate
and destination with fresh connections and input queues. The local supervisor
supplies the opener, input port and any witness dialer. A closed input queue
requests a confirmed stop. Cancellation stops retries. Only the isolated
runner uses this protocol. A connection alone cannot authorize input.

1. Begin with a committed pair or a completed 1.8 decision. Set
   `PairRun.Scope` to the saved pair digest or the current selection's
   handoff digest. All members independently approve the same
   `LeaderRecovery`. The candidate needs direct pinned links to every
   active member. An observer holds its journal lock without injecting input.
2. Each member holds its exclusive journal through cleanup. A receiver
   with uncertain key release cannot vote, even after lease expiry. A
   disconnected sender can reconcile its reservation at the fresh barrier.
   Compare all term floors, propose a higher term and persist one
   `leaderVote` per member before acknowledging. Each vote binds the view
   (including revision and membership), candidate, target and term.
3. Only unanimous replies permit `RecoverDirect` to project the active
   workspace to the reviewed route. Reserve a still higher input term and
   create a new session, lease and stream. Witnesses acknowledge pulses
   before activation and each renewal. A failed pulse stops the sender.
   Both wall and monotonic gaps invalidate stale agreement or input.
4. On interruption, discard the coordinator and stop the receiver. Retry
   with bounded backoff and a new election above every persisted floor.
   Neither partial votes nor an expired two-second lease authorize a
   successor. Permanent absence or uncertain OS cleanup keeps recovery
   blocked. The runner never changes the approved candidate on its own.

To roll back, cancel the retry loops and confirm release on every member.
Call `PairJournal.DisableLeaderRecovery` locally under each exclusive lock.
This clears the optional vote and retains the highest term. While enrolled,
ordinary pair operations and workspace changes are blocked. See 1.18 for
the limited checkpoint restore path. Resume reviewed
pair operation only after leaving recovery mode. Do not delete the journal.
The tests use pinned in-memory connections, disposable stores and test input
ports. They do not establish native suspend behavior or physical host safety.

## 1.10 read-only desktop readiness

Open Diagnostics and expand Device details to inspect the saved local
transition, the selected connection, both input capabilities and the last
peer response. The desktop requests the [local readiness snapshot](../agent/management-contract.md#workspace-readiness-110-preview)
only while the details are visible. It expires evidence after six seconds
and offers one next action per PC. Earlier agents retain the existing
diagnostic view. The original aggregate migration check remains separate.

A saved decision is local to the machine. No remote journal is fetched.
Experimental runners do not expose legacy session capabilities. Their
link remains unconfirmed in this view. This step enables no new input
route, peer activation, automatic recovery or installer behavior.

## 1.11 joint activation and withdrawal rehearsal

The [interactive preview tool](../cli/command-contract.md#joint-cutover-rehearsal)
and a pair of agents built with `workspace_preview` exercise the initial
two-device decision using disposable, already paired profiles. Production
agents do not implement this operation. This step does not expose a
desktop action, connect an OS input port or start automatic recovery.

Both operators review their own staged settings. The agents use an
independent TCP port on the saved connection address and require fresh
pinned TLS with the workspace protocol. Before the first durable prepare,
both sides must understand the same intent-specific frame and agree on
operation, topology revision, displays, reciprocal routes and grants.
The ordinary input path is excluded during the exchange. A prepared
journal continues to exclude it after interruption. The peers exchange
their persisted term floors before committing and acknowledge again
after writing the result. A lost final reply is an uncertain outcome.

Replay the identical operation on both endpoints. A prepared side can
finish with a newly prepared peer. A committed side can repeat its
acknowledgement. Withdrawal also supports a one-sided prepare by recording
the matching operation on the missing side before retirement. A retired
endpoint can acknowledge withdrawal again but cannot reactivate that
operation. Never discard staging on either side until both report retirement.
An explicit manual stop stays in effect throughout. Withdrawal restores
legacy admission without starting a connection.

The tests cover local API review, pinned loopback TCP, cancellation before
approval, grant mismatch, abrupt process exit after a single journal write,
lost commit and retirement replies, and rollback with a nontrivial term floor.
They do not prove physical screen identity or cross-host installer behavior.

## 1.12 native input preview

[Explicit input approval](../cli/command-contract.md#native-input-preview)
starts the product supervisor on the reviewed pair. The preview requires
one display per host and uses the installed Windows input worker or both
Wayland portal endpoints. It excludes alternate targets and portable
fallback. The staged display IDs remain operator supplied.

On a pinned workspace stream the peers reconcile the durable term floor,
reserve the next term on each receiver and confirm it before passing v2
frames to the existing bidirectional lease engine. The connection owns
the term. Each crossing uses the engine's session and epoch checks.
A desktop switch or lock ends the old input queues. Recovery rechecks
trust and the committed review on a fresh stream. Portal waiting and
expiry use the paired management channel. An incomplete recovery report
or unconfirmed worker release leaves the journal reserved and blocks
another start and withdrawal.

Loopback tests use substitute desktop devices and real TLS and lease
processing. Physical key release, service interruption, suspend and
permission dialogs on real Windows and Wayland hosts remain release gates.

## 1.13 independent input and data jobs

This internal experiment is off by default. On both ends of a dedicated
pinned connection, pass a locally approved `PairTransfer` with
`Independent: true` to `Operations.RunWorkspacePair`. No remote message
enables the mode. A mixed-mode connection fails before any object data.
Keep the default for serial sessions and for deployment.

- Start only after commit. Up to four distinct local job IDs may run.
  Each job uses its own connection and context. A job never commits an
  input term, changes the selected input peer or releases pressed keys.
  A direct input session can control C while A sends a file to B in the
  same approved space. Layout edits and leader recovery remain exclusive.
- Both ends bind the job to the operation, projected pair, direction and
  active selection digest. They recheck the durable review and live trust
  after staging and exchange verified and release decisions before
  publication. Cancellation before release blocks publication. Once
  publication wins admission, a new membership vote must retry after
  completion. A lost final receipt can still leave a published file.
- A new selection closes admission and cancels outstanding jobs before
  voting. Retained files keep their last verified checkpoint. Resume
  requires the original job ID, fresh authorization and matching proof.
  A focus change never retargets a staged object. To revert, stop the
  independent jobs and omit the flag at both ends. No schema change is
  required.

Run `go test ./internal/residentagent -run '^TestWorkspaceJobs' -v`.
The tests use isolated identities, TLS over in-memory streams and a
recording input port. Compare key-down/up p95 with and without a 16 MiB
transfer. Keep concurrent jobs opt-in until real devices show at most
10% regression and no publication to an unintended recipient.

## 1.14 desktop clipboard and file integration

With `workspace_preview`, the existing authenticated desktop channels
check the committed workspace in addition to local consent and peer trust.
The local device is the journal owner even when the selected view is rooted
at another coordinator. A focus change does not change the recipient.
Clipboard selection remains explicit. The preview neither records history
automatically nor changes how single-use portal restore tokens are stored.

- Automatic sharing, a direct shelf send and a separately accepted shelf
  offer keep the existing desktop transport and copy IDs. A local shelf
  copy cancels any pending send confirmation. On Wayland, recheck the
  expected peer after reading a remote value and before installing it.
- The isolated `Operations.WorkspaceCopy` and `RunWorkspaceCopy` adapter
  accepts a matching descriptor on a dedicated workspace stream. It
  consumes the current desktop selection and publishes through the same
  incoming queue. A transfer receipt is distinct from a desktop apply
  acknowledgement. The caller supplies the reviewed descriptor and socket.
  The desktop does not start a second background sender.
- Folders and multiple destinations use the existing batch and recipient
  queues. Each peer must have reciprocal file grants because a control
  frame can contain both an offer and a receipt. The retained single-file
  workspace path also records verified publication in the local received
  history, keyed by sender and job ID. Only a completed history record
  enables opening the folder. Replacement approval is still mandatory
  when resuming against a new receiver key.
- Before activation, resolve pending files, mismatched clipboard consent
  or asymmetric file grants. An incompatible review does not start a new
  local prepare. Keep the previous mode and review both profiles. After
  activation follow the joint withdrawal procedure to roll back.

Run `go test -tags workspace_preview ./internal/residentagent -run TestWorkspaceDesktop`.
These are isolated tests with local API clients and paired agents. They do
not prove physical pastes or desktop shell behavior. The opt-in concurrency
gate from 1.13 remains unchanged.

## 1.15 mixed-scale boundary preview

The desktop overlap editor draws the two facing edges in placement order.
Drag either endpoint or focus it and use arrows. The slider follows the
same segment progress on both tiles. The local readout uses zero-based
desktop coordinates after rotation and scaling. Windows uses physical
units and Mutter uses its active layout mode. Peer positions remain
percentages because the existing profile carries no remote resolution.
A changed local review key requires another look before saving. Ambiguous
native displays block the affected choice. No raw monitor ID enters the UI.

The settings editor still writes the existing pair profile. To revise an
activated workspace, use the [joint review](../cli/command-contract.md#joint-layout-review)
on both preview agents while stopped. Approval never starts input.
The next native session uses the committed edge and spans. Withdrawal
leaves the original profile intact.

For split rehearsals, a caller with current target snapshots can check
the selected destination before dialing. The receiver always validates
its own screen. ReconfirmTarget drafts only the changed destination with
the same physical identity. Approve the new split digest separately.
Multiple destinations cannot be restored through two-device history.
Physical hotplug, mixed-DPI and pointer accuracy still need native trials.

## 1.16 selected three-device input

Use the existing selection protocol with a coordinator A and two peers B
and C. Both direct links need independently approved pair projections.
The selected space can also describe B to C and C to B crossings. These
routes describe display adjacency. They grant no input authority.

1. Read the completed selection with `SelectionRecord.Current`. Keep its
   full `HandoffDigest` as `PairRun.Scope`. A prepared or partially
   delivered decision cannot start the coordinator.
2. For continuous input, call `InputView(local)` on that same document at
   each endpoint. Review the resulting active view digest and supply it
   with the view in `HandoffRun`. Only A is the physical source.
   Keep the receiver's independent entry check. The A to B stream must
   release all pressed input and acknowledge release before A can open
   input to C. A warm connection never grants a lease.
3. For one split crossing, use `SelectedSplit(display, edge, screens)`
   on the coordinator-rooted document. Snapshots are keyed by device ID.
   Review the split digest on each endpoint. The two routes, device
   assignments and projected pair digests are derived from the selection.
   Each receiver still checks its current screen. A gap selects no peer.
4. In a running selected handoff, the main device cards can request the
   next directly authorized device without choosing a profile. A manual
   switch uses the midpoint of a single unambiguous outgoing span.
   The input owner, rather than the saved default, determines the return
   card. A stale click cannot transfer into a later lease.

Both modes record the actual peer in the existing selection journal.
An uncertain release blocks a different destination. Reconcile with the
recorded peer through a scoped pair run before attempting another move.
Cancel a pending selection with the same review before commitment.
After commitment finish delivery and choose the earlier space with a new
attempt and higher revision. No history or pairing reset is necessary.

Run `go test -race ./internal/residentagent -run TestWorkspaceSelection`.
The harness supplies trusted boundary events, direct connections and
recording input ports. The desktop picker operates inside an already
started selected handoff. It cannot bootstrap three native desktops,
approve a new roster or enable arbitrary peer routing.

## 1.17 crossing measurements and experiment retirement

The selected three-agent trial keeps A as the physical source and
alternates B → C and C → B. Each round uses the same voted roster, pinned
TLS over in-memory connections, real journal writes and a recording input
port. Cold, candidate TLS and candidate TLS with early codec preparation
rotate first position. The driver waits for candidate readiness before
the measured event. These are successful prediction trials, not estimates
of the prediction hit rate. Expiry, slow preparation, cancellation and
unselected receivers are tested separately.

- `BoundaryHandoff` maps a supervisor's boundary intent to a reviewed
  route and retains `DecidedAt` from before queueing. Manual switches
  without a detector timestamp do not produce a boundary interval.
- `LeaseCommitted` follows a successful coordinator commit, before the
  durable sender reservation and wire commit. This interval excludes
  release, connection setup and most preparation work.
- `InputDelivered` follows the first successful receiver delivery per
  lease. Both durations end at this mark and overlap. Do not add them.
  An input port is not evidence that a target application processed input.

`HandoffRun.Timing` is an optional nonblocking local channel of phase and
timestamp only. No input, clipboard data, peer identifiers or timing frames
are sent or persisted. Keep it open until the run exits. Discard incomplete
or unordered samples. Use a common monotonic clock for loopback. For real
Wi-Fi qualification, measure the physical edge and first target app event
with a shared external time base. Never subtract local clocks on different
PCs. Count unselected input independently on all receivers.

Run timing trials without race instrumentation or concurrent builds.

```sh
go test -tags krasis_latency ./internal/residentagent -run '^TestSelectedCrossingLatency$' -v -count=3 -timeout 18m
go test ./internal/residentagent -run '^TestSelectedCrossing(Equivalence|Conditions)$' -count=1 -v
```

Each idle trial excludes four warmups per mode and reports nearest-rank
p95 and p99 for 200 samples per mode **per direction**. The conditions
test uses the boundary detector with synthetic movement during an
independent 16 MiB transfer and after a simulated suspend drain followed
by a new session. It checks the published bytes and confirms speculative
connections cannot enter during the drain. These are functional checks,
not percentile samples or real OS sleep measurements.

Selected handoffs can overlap independent jobs within the same committed
scope. Existing job admission and publication checks still apply. No
split, roster edit or unscoped handoff gains concurrent file access.

Keep the ordinary path as default. At most two candidate connections
can be prepared for 750 ms each, including dial time. Enable TLS by
default only after at least 20% lower physical boundary p95 in both
directions across three independent Wi-Fi trials with at least 200
samples per mode and direction and zero unselected input. Require a
further repeatable 10% p99 reduction for early codec preparation.
The harness retains the comparison and identity checks. No desktop
preference or automatic rollout is enabled by loopback performance.

### Local comparison

Three complete runs, with 200 observations per row and mode, recorded
zero deliveries to unselected ports. Entries below are milliseconds.
Each cell gives boundary p95/p99 followed by commit p95/p99. The idle
driver submits a timestamped synthetic event immediately before the
first move. A separate incomplete run hit the per-round deadline and
was discarded in full, then repeated without changing the deadline.

| Run | Direction | Ordinary | TLS candidate | TLS plus codec |
| --- | --- | --- | --- | --- |
| 1 | B → C | 62.48/107.29 · 10.94/29.74 | 38.25/75.78 · 12.25/33.94 | 39.51/86.13 · 13.19/46.02 |
| 1 | C → B | 55.50/136.13 · 8.02/45.30 | 39.24/91.81 · 9.42/24.92 | 46.96/96.04 · 14.47/43.66 |
| 2 | B → C | 97.87/140.23 · 27.99/50.36 | 69.37/93.05 · 28.32/49.19 | 74.62/109.60 · 28.32/50.93 |
| 2 | C → B | 98.99/150.54 · 21.72/47.20 | 61.57/99.83 · 17.65/44.19 | 71.78/104.50 · 28.35/42.38 |
| 3 | B → C | 38.29/100.75 · 6.71/44.19 | 20.25/68.02 · 5.86/31.82 | 27.17/113.89 · 7.22/42.70 |
| 3 | C → B | 37.93/98.64 · 7.61/38.99 | 30.89/74.99 · 7.85/35.57 | 41.05/97.38 · 10.08/43.34 |

Candidate TLS reduced local boundary p95 by 18.6–47.1%. It missed the
20% threshold on one return direction and remains experimental. Adding
codec preparation increased boundary p99 on all six comparisons.
Neither path qualifies for adoption. Treat these host-dependent results
as a reproducible procedure, not a latency guarantee.

## 1.18 saved unanimous recovery rehearsal

Use `Operations.ResumeWorkspace` in the isolated runner after the initial
reviewed election. A saved local vote fixes the workspace digest, candidate
and destination. The supervisor uses the local journal identity to pick the
remote endpoint, including on witnesses whose shared view names the hub.
The host supplies a cancellation-aware direct opener with fresh queues and
a thread-safe input readiness probe. The opener must finish dialing within
its context and return a connection that outlives the dial context.

A manual stop cancels a pending dial. A closed input gate waits for desktop
readiness. Permission loss prevents input and causes a fresh election when
ready. Network loss retries with backoff, capped at two seconds. All members
must participate again. An uncertain receiver release still blocks voting.
Disabling recovery during a dial invalidates the request and preserves the
term floor. Use the 1.9 rollback procedure.

A waiting `ResumeWorkspaceFile` request opens a separate connection only
after the local input lease is committed. Both endpoints must request the
same retained file. Restore checks the peer, term, scope, original grant and
spool proof. Do not submit new files or replacement approvals in this mode.
Lease loss cancels unfinished work before input cleanup. Submit another
restore request for a later lease. Never replay a completed publication.

The authenticated readiness client opts into optional `recovery` and
`missing` fields with `X-Krasis-Recovery: 1`. Missing refers only to the
queried peer. Diagnostics uses its local alias and returns no roster or
certificate pins. Older clients retain the original response shape.

Run `go test -tags workspace_preview ./internal/residentagent -run 'TestWorkspace(Resume|Recovery)'`.
Three isolated agents use disposable journals, pinned streams and test
input ports. Production startup, native permission providers and a physical
three-PC trial remain release gates. Measure readiness-to-input p95 against
10 seconds after repeated partitions, suspend, delayed replies, previous
owner return and protected input interruption. Require zero overlapping
owners and zero stuck keys before rollout.

## 1.19 staged cutover and rollback

The initial ceiling is **TEST**. Standard agents report **OFF** and retain
the legacy management and update contracts. The Linux dedicated APT index
and the Windows launch record and signed feed remain the sources for
installed and candidate versions. The desktop heartbeat reports the app
version. The running agent supplies mode and cohort independently through
[update inspection](../agent/management-contract.md#workspace-rollout-reporting).
A matching generation never implies peer support.

1. Use isolated `workspace_preview` builds on disposable paired test PCs.
   The running management services must have a fresh matching cohort before
   activation. Standalone protocol rehearsals without a management service
   still require mutual pinned agreement before the first journal write.
2. After passing the physical gates, review a change to
   `reviewedWorkspaceStage` in `internal/residentagent/workspace_desktop_preview.go`.
   Build the applicant cohort with the linker setting
   `-X github.com/0disoft/krasis/internal/residentagent.workspaceAudience=OPT_IN`.
   Both operators must still review and approve the same direct pairing.
3. For VERIFIED, record approved local and remote OS combinations in
   `verifiedCombinations` in both directions before raising the ceiling and
   building that cohort. The allowlist is empty. Verify each release again.
   Keep the 1.17 speculative path disabled. Do not promote a rehearsal
   artifact to the signed Windows or APT channels.

Before widening, test Windows first, Ubuntu first, both upgrades together,
an offline return, active input and files during updates, and interrupted
withdrawal on physical devices. Require no lost pairings, concurrent owners
or duplicate publications. The CI role-order simulations are not OS trials.

On failure, freeze distribution. A ceiling of OFF blocks new admissions
in a preview build while preserving withdrawal. Stop the running input
source and confirm OS release. Drain jobs and leave recovery mode using the
1.9 procedure. Withdraw on both hosts, replay the same withdrawal if needed,
and verify both tombstones and original pairing pins. Only then return to a
compatible signed build. Never delete the journal or boot a legacy binary
that cannot honor the fence while either side is still enrolled.

## Release gates

| Target | Implemented isolation boundary | Required before shipping |
| --- | --- | --- |
| 1.0 | Device and display document, staging, separate TLS and frame codecs with renewable product pins | Cross-host ID agreement, active store cutover and downgrade drills on both platforms |
| 1.1 | Bounded pair geometry history and interrupted commit replay | Native review UI, physical display validation and two-host power-loss drills |
| 1.2 | Signed continuity, explicit lost-key review, fresh profile bootstrap and directional reapproval | Desktop review, proof handoff and physical reinstall drills |
| 1.3 | Split runner, GNOME and Windows discovery, offline draft editing | Desktop review and input wiring, mixed-DPI and physical hot-plug trials |
| 1.4 | Direct source, authenticated release before next dial, three-agent round trip | Native crossing events, desktop review and three-host OS release evidence |
| 1.5 | Two bounded TLS candidates, exclusive selection and loopback latency trials | Physical Wi-Fi p95 gate and OS-level nonselection checks |
| 1.6 | Test-only prepared codecs, identity checks and stale-frame rejection | Deferred pending repeatable 10% p99 reduction and native validation |
| 1.7 | Protected file checkpoints, one receiver replacement and publication replay | Desktop review, expiry cleanup and physical reinstall trials |
| 1.8 | Union voting, durable commit or cancellation, crash replay and scoped data | Native integration, physical network partitions and coordinator recovery |
| 1.9 | Persistent unanimous votes, automatic retry and witnessed lease renewal | Desktop wiring, real network partitions, host power loss and native suspend trials |

The coordinator consumes trusted local decisions. Its booleans and acknowledgement
maps are never wire authority. The receiver expires idle leases and retries outstanding key releases on Stop.
A supervisor must persist the term floor,
clear pressed state on every loss and fence injection against concurrent revocation.
Keep live g-series control and update channels unchanged until these gates pass.
