# ADR 0020: Drain retired inbound heartbeats after local return

- Status: Accepted
- Owner: cherr
- Scope: runtime local-return Late heartbeat of the same session as the tombstone.
- Follow-up relationship: ADR complements the input-only post-return drain of 0016 up to heartbeat

## Context

ADR 0016 drains late input frames of the same retired inbound session without injection after the
destination returns locally. However, if the heartbeat that was already being transmitted arrived late, a
liveness error occurred just because the runtime was `LOCAL`, which could cause peer session failure and
unnecessary reconnect immediately after normal return.

## Decision

- The local return tombstone continues to preserve the retired inbound session·epoch identity.
- In `LOCAL`, the late heartbeat of the exact retired inbound session is drained successfully.
- drain keeps the runtime at `LOCAL` without reactivating liveness or updating the deadline/last-observed
  state.
- An identity mismatch between the heartbeat of another session and the `LOCAL` heartbeat without a
  tombstone continues to be an error.
- New session activation is only possible with fresh identity according to existing tombstone rules.

## Results

Competition between normal returns and remaining heartbeats in the network is not promoted to session
failure. On the other hand, the fail-closed boundary is maintained because stale or other peer generation
cannot revive the `LOCAL` runtime.

## Alternatives

- Allow all `LOCAL` heartbeats: stale sessions are rejected because they pollute liveness.
- All `LOCAL` heartbeat errors are maintained: a reconnect churn can be created for each normal return, so
  it is dismissed.
- Heartbeat removal only in transport: Dismissed as it does not eliminate contention with frames already
  in the receiving queue.

## Verification gate

- exact retired session heartbeat succeeds, runtime remains `LOCAL`, liveness inactive.
- Any other session heartbeat is an error and does not change the runtime state.
- Even if late input and heartbeat are mixed, there should be no injection, reactivation, or residual held
  input.
