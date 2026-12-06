# ADR 0005: Use one coordinator for session semantics and heartbeat writes

- Status: Accepted
- Owner: cherr

## Context

ADR 0003 serializes the frame byte write of one peer connection. However, currently runtime transitions
and frame writes are not serialized into the same semantic unit. After the heartbeat sender of a separate
goroutine reads the active snapshot, the destination return sets the runtime to `LOCAL` and `LeaseRevoke`
can be used first. At this time, if a late heartbeat is recorded after revoke, the peer receives the
heartbeat of an already ended session and processes it as a connection fault.

The writer mutex alone only guarantees that frame bytes are not mixed. Between `LeaseRequest`, grant,
reject, revoke, input and heartbeat, there is no guarantee which runtime decision came before which frame.
Since heartbeat cadence and timeout have not yet been measured for Phase 0, there is no basis for setting
the product default values.

## Decision

- For each authenticated peer connection, one `SessionWriteCoordinator` owns the control transition and
  outbound semantic frame order.
- The heartbeat scheduler, boundary controller, lease responder, return controller, and input sender do
  not call the connection writer directly. They all use the same coordinator operation.
- Control dispatch that changes the outbound transmission status, such as grant, reject, and revoke
  received from a peer, also goes through the coordinator. Although it does not lock the read loop itself,
  the runtime application of the command is placed in the same semantic order as a concurrent heartbeat or
  local revoke operation.
- Each operation rechecks the current session, lease, epoch, and runtime state within the coordinator
  lock, reserves the necessary transition or input sequence, and then encodes and writes the frame. The
  runtime internal mutex is not directly held during network I/O.
- If it is unclear whether the write was successful, do not revert and reuse the sequence or transition.
  Fail-safe cleanup of existing sessions and restart only with new connection and new session.
- The heartbeat is only sent to the exact current session, which is `INBOUND_ACTIVE` or `OUTBOUND_ACTIVE`.
  It is not sent from `LOCAL`, `PENDING`, `REVOKING`, and `FAULT`. If revoke acquires a coordinator first,
  subsequent heartbeats are discarded without using a frame. If the heartbeat is acquired first, revoke is
  recorded after the frame write is completed.
- The heartbeat interval and peer timeout must be explicitly injected by the caller, and the timeout must
  be longer than the interval. The product default value is `UNDECIDED` until the actual congestion and
  power saving experiment of the two devices. The Phase 0 report records the two values used in
  execution and checks for consistency in pair and sequential aggregation.
- Phase 0 measurement aggregates only the reception gap within the session, which is equal to the number
  of successful heartbeat transmissions and receptions. The session ID is only used for reconnection gap
  reset and is not saved in the report. The observer only performs short in-memory aggregations outside of
  successful semantic operations and does not perform network or disk I/O.
- The timeout decision uses local monotonic observation rather than peer timestamp, and after acquiring
  the coordinator, the current time is read so that the waiting time is not omitted from the deadline. A
  timeout or heartbeat write failure attempts to converge `ReleaseAll` and `LOCAL` in the bounded cleanup
  context. This cleanup context does not inherit session cancellation, so simultaneous cancellation does
  not preempt held input releases.
- If the cleanup coordinator is not acquired within the time limit, the runtime is not changed outside of
  the coordinator. In return errors, not only the cleanup deadline but also the original session fault
  that started cleanup is preserved, allowing higher-level supervisors to determine both the cause and
  incomplete cleanup.
- If the first cleanup operation remains in `FAULT` and the bounded context is still valid, the already
  defined `FAULT_DETECTED` recovery transition is executed exactly once within the same coordinator. A
  transient `ReleaseAll` or `RESUME_LOCAL` failure can be recovered, but if it continues to fail, the
  remaining pressed token and `FAULT` are maintained without an additional loop.
- After acquiring the heartbeat reception coordinator, read the new local observation and first determine
  whether the current liveness has already reached the timeout. The expired lease does not renew
  `LastObserved` due to the late-arriving heartbeat and converges to `ReleaseAll` and `LOCAL` cleanup.
- The session ID contract of `HEARTBEAT` payload v1 does not change. The need to add an epoch is
  determined by separate protocol ADR when evidence of an actual stale session conflict arises.

## Verification contract

- The order in which revokes are written after heartbeat writes are completed.
- Order in which pending heartbeats are not recorded if revoke is confirmed first
- Heartbeat is not recorded before grant and after cleanup
- When the heartbeat stops, the held input of the destination becomes `ReleaseAll` and both sides converge
  to `LOCAL`.
- Even if heartbeat writes are blocked or fail, the coordinator and runtime are not locked indefinitely.
- If the deadline passes while waiting for the coordinator, the heartbeat will not be sent at the past
  ticker time.
- A heartbeat received after the deadline is reached releases the held input without reviving the expired
  session.
- Even if deadline judgment and session cancellation overlap, held input cleanup is completed.
- The cleanup coordinator acquisition timeout does not determine the original session fault.
- In case of partial `ReleaseAll` failure, the successful token is not released again and only the
  remaining token is retried once.
- If the recovery retry fails, `FAULT` and the remaining tokens are maintained without infinite
  repetition.
- Phase 0 evidence of different intervals or timeouts does not pass
- Phase 0 report without session gap evidence, such as heartbeat transmission and reception, does not
  pass.

## Results

It is better to introduce a coordinator than to immediately attach a heartbeat timer. If this order is
reversed, the application semantic order is broken again on the byte-level ordered stream. Since the
coordinator adds one lock to the input hot path, contention must be checked in actual polling-rate
measurements.

`SessionWriteCoordinator` is connected to boundary request, grant/reject/revoke dispatch, destination
grant, return revoke, input, heartbeat write and failure cleanup. Context cancellation is possible even
while waiting for a coordinator lock, and in case of read/dispatch failure, the connection is closed first
to wake up blocked writes and then bounded cleanup is performed. Source suppression is turned off both
before waiting for cleanup and after acquiring the coordinator, so it does not remain turned on again
after concurrent activation. Inbound input and heartbeat dispatch are also executed in the same
coordinator operation, and malformed control is transferred to coordinated cleanup after connection
closure without directly changing the runtime. The heartbeat receive operation first checks the existing
deadline based on the reading time after waiting for the coordinator, so frames that reach the timeout are
not included in the observation evidence or the session is extended.

This ADR does not confirm the heartbeat number or allow a separate heartbeat connection. Add a transport
decision to replace ADR 0003 only when head-of-line blocking is actually confirmed in a single ordered
stream. A periodic sender and deadline worker were implemented that only operate when the caller
explicitly injects the `heartbeat interval < peer timeout` policy. If there is no policy, the worker will
not be started and the product default is still `UNDECIDED`. `agent-session` receives the two values as
required and records them in the v5 report in millisecond units, and the pair checker and sequential phase
0 checker each verify that the values match at the same location and across all four devices. Even if
the collection date is different for each location, this contract is the same.
