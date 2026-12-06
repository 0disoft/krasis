# ADR 0009: Make destination cursor entry reversible before granting control

- Status: Accepted
- Owner: cherr
- Scope: inbound lease request and Windows cursor adapter

## Context

The destination moves the cursor to the opposite side of the source edge before approving the inbound
lease. If `GrantInbound` or grant frame write fails after moving the cursor, the runtime is restored to
`LOCAL`, but only the cursor can remain at the end of the screen. Conversely, if you fail and
unconditionally overwrite the old coordinates, the latest cursor position directly moved by the user after
the entry will be damaged.

## Decision

- The cursor adapter contract is divided into three stages: `PrepareEntry`, `CommitEntry`, and
  `RollbackEntry`.
- `PrepareEntry` snapshots the coordinates before moving, moves to the entry coordinates, and reads the
  actual coordinates again to confirm success. Only one pending entry is allowed in the same adapter at
  the same time.
- The destination order is return detector arm, cursor prepare, inbound runtime grant, grant frame write,
  and cursor commit. Cursor movement has an unconfirmed effect until the grant frame write is successful.
- If it fails at any stage after prepare, it disarms the return detector and attempts rollback to a
  bounded cleanup context that does not inherit cancellation from the calling context. Original failures
  and rollback failures are preserved together.
- The snapshot coordinates are restored only if the current cursor is the same as the entry coordinate
  confirmed by prepare just before rollback. If the coordinates are already different, it is assumed that
  the user or other input has taken ownership and is not overwritten.
- If ownership cannot be confirmed because the actual coordinates after the entry cannot be read, it is
  not restored unconditionally and an uncertain status error is returned.
- `entries` of success evidence increases only at commit time, not at prepare time.

## Results

Even if a runtime grant or network write fails after authorization is granted, the destination cursor is
restored to its original location to the extent possible. If the user's cursor moves after an entry, it
will not be overwritten with an old snapshot. Compensation failures remain with session failures
regardless of the original failure.

Since there is no compare-and-set in the Windows cursor API, a very short race window remains between
rollback's check of the current coordinates and the actual restore call. Before an experiment that
overlaps physical mouse movement and grant failure on two devices, this decision alone does not prove
complete cursor ownership.

## Alternatives

- Unconditional snapshot restore on every failure: Dismissed as it can overwrite the user's latest cursor
  movement.
- Move the cursor after the grant frame write: Immediately after the source receives the grant, it is
  dismissed due to an order hole in which the destination entry is not yet prepared.
- Separate ready/commit network round trip added: Until there is physical device evidence that a stronger
  consensus is needed, the benefit is small compared to the protocol complexity, so it is postponed.
