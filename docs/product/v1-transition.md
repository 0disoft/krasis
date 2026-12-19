# Workspace v1 transition

Status — experimental, opt-in staging only. No release or live protocol change.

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

## Release gates

| Target | Implemented isolation boundary | Required before shipping |
| --- | --- | --- |
| 1.0 | Device and display document, staging, separate TLS and frame codecs with renewable product pins | Cross-host ID agreement, active store cutover and downgrade drills on both platforms |
| 1.1 | Atomic proposal and bounded operation history | Versioned active snapshots, verified restore after crash |
| 1.2 | Local replacement retires old keys and removes grants | Signed continuity and explicit reinstall review UI |
| 1.3 | Confirmed display spans, inclusive conflict detection and mapping | OS display discovery, editor and hot-plug trials |
| 1.4 | Direct physical-source authorization, serialized receiver and timed ReleaseAll | Authenticated remote release and OS ReleaseAll evidence |
| 1.5 | Expiring route reservations without input authority | Network preparation and measured handoff latency |
| 1.6 | Full control binding, 38-byte input referencing one binding | Live stream negotiation, measurements and fault injection |
| 1.7 | Checkpoint admission checks both endpoints, content, grants and expiry | Persist verified offsets, file scope and transfer integration |
| 1.8 | Revision agreement across both member sets | Durable distributed commit and recovery |
| 1.9 | Unanimous release model and stale-term rejection | Persistent terms, authenticated votes, partition and suspend trials |

The coordinator consumes trusted local decisions. Its booleans and acknowledgement
maps are never wire authority. The receiver expires idle leases and retries outstanding key releases on Stop.
A supervisor must persist the term floor,
clear pressed state on every loss and fence injection against concurrent revocation.
Keep live g-series control and update channels unchanged until these gates pass.
