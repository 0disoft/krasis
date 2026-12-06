# ADR 0016: Drain matching late input without injection after local return

- Status: Accepted
- Owner: cherr
- Scope: session runtime input ordering, peer connection cleanup and supervisor retry

## Context

After applying ADR 0015, the gram13→HP15 experiment injected destination pointer 878 times and button
down/up 21 times as normal, but the connector ended with `agent_session_failed` in about 47 seconds. The
maximum gap in both heartbeats was less than 800ms and far from the 3000ms timeout, but the connector
recorded `activeCount=2` and `sessionFailures=1`, and the listener recorded `activeCount=2`,
`sessionFailures=2` and `peer-session`.

The return controller first organizes the destination runtime as `LOCAL` and then writes revoke to
transport in the opposite direction. Input frames that have already entered the source→destination writer
just before the source receives revoke can arrive after local cleanup of the destination. The existing
runtime treated all input received from `LOCAL` as wrong-direction protocol failure and closed the
connection. This Close error was already included in the session error, but the supervisor reclassified it
as an independent cleanup failure, allowing the terminal to be terminated immediately on the second
connection.

## Decision

- The successful `RevokeLocalReturn` leaves only the just discarded inbound `sessionID`, `epoch`, and
  `NextSequence` in memory as a retired stream tombstone.
- While the runtime is `LOCAL`, inputs that match the exact session/epoch of the tombstone and the next
  consecutive sequence are successfully drained by advancing the sequence without injecting any action.
- Other sessions, different epochs, duplicates, sequence gaps, exhausted streams and invalid actions will
  still result in errors.
- If the new inbound grant is successful, the previous tombstone is immediately discarded. In active
  lease, inputs with different sessions or epochs are fail-closed as before.
- Peer revoke, generic failure, and outbound transition do not promote a retired stream to new privileges.
- If the error returned when the supervisor closes the connection is already included in the session
  error, it is considered that the owner of the connection attempted to close, and `LOCAL` cleanup is
  followed by backoff/retry.
- Independent connection close failure, partial acquire close failure, and source close failure that are
  not included in the session error are terminal as before.

## Results

Opposite direction contention between normal returns and in-flight inputs does not break long-term peer
connections. Late input is not applied to the screen and is consumed only in the exact ordered tombstone,
so it is not transferred to a new lease or another peer session. Instead of unconditionally ignoring Close
errors, retry is allowed only for the same errors that the session owner has already observed.

In reality, a separate re-test is needed to determine whether `supervisor.activeCount=1` and
`sessionFailures=0` are maintained through multiple round trips through one connection between the two
devices and whether the remote Precision Touchpad wheel is injected into the destination.

## Alternatives

- Ignore all input from `LOCAL`: Even authenticated connections are dismissed by hiding other
  session·epoch attacks and protocol bugs.
- Grace sleep before sending revoke: The transport order is not guaranteed and the hook callback is
  delayed and dismissed.
- Ignore all Close errors: Unowned sockets and partial acquire failures can be hidden and dismissed.
