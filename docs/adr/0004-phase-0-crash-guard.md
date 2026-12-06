# ADR 0004: Run the Phase 0 input crash guard as a separate process

- Status: Accepted
- Owner: cherr
- Scope: `krasis-lab agent-session` Phase 0 Experiment

## Context

If the destination agent dies after sending a synthetic key-down or button-down, the `PressedState` and
cleanup code inside the process also disappear. Even if the peer is alive, the Windows input state of the
dead destination cannot be released on its behalf. The method of updating the file journal after down
injection can cause the token to be lost in a crash between two tasks, and the method of writing the file
first can create an unnecessary up in a crash before the actual down.

## Decision

- `agent-session` of Phase 0 separately executes the same `krasis-lab.exe` in the hidden
  `crash-guard-internal` role.
- agent and guard only use the inherited anonymous stdin/stdout pipe. It does not create listener ports,
  named pipes, shells, current directory searches, or long-term storage journals.
- The agent sends `PREPARE_PRESS` before discrete down and calls `SendInput` only after receiving the
  guard's ACK. After up injection is successful, send `RELEASED` and receive ACK.
- If the parent dies and the pipe goes EOF, or a protocol error, write failure, or normal disarm occurs,
  the guard injects all the memorized tokens up in the reverse order of the first down.
- The protocol only allows versioned 12-byte fixed commands and 8-byte ACKs and maintains up to 256
  pressed tokens. It does not transmit or record raw characters, pointer coordinates, session ID,
  certificates, or window information.
- Each IPC round trip and guard termination wait is limited to 2 seconds. If no ACK is received, the pipe
  is closed and the guard is terminated, the agent session fails, and the runtime lock is not occupied
  indefinitely.
- Normal termination is also successful only after the guard releases the remaining tokens. If the guard
  terminates first, the agent session fails and reconnection does not continue.
- Guard records separate JSON evidence in an atomic no-replace manner before termination. The report
  contains only device alias, build, termination reason, and aggregate attempted/released/remaining, but
  no token code. Failure to write evidence is visible to the parent as a guard process failure.
- This decision does not confirm the installation topology. Official agent, single-instance, code signing,
  process ACL, and updater boundaries are determined in a separate ADR after Phase 0.

`SendInput` The distinction between prepare cancellation and repeat press according to the certainty of
failure is supplemented by ADR 0008 with the protocol v2 follow-up contract of this decision.

## Results

Even after the destination agent crashes alone, the independent process can release the synthesized
key/button, and the parent forced termination and EOF recovery can be reproduced with a subprocess test.
Guard ACK just before down is a fail-safe sequence that selects rare unnecessary up over stuck input.

The normal agent report refers to the `DISARM` guard report in the same directory, and the strict checker
compares device/build with zero recovery. In a parent crash, even if there is no agent report, the
`PARENT_EOF` guard report remains and is used for a separate recovery checker and sequential phase 0
tally.

If the guard itself and the agent die at the same time or the OS stops, the impact of tokens such as
Windows security desktop, administrator privilege boundaries, and actual physical keys being pressed at
the same time cannot be proven by this structure alone. The product will not be upgraded to product safety
until it passes the forced shutdown test on the four target devices.

## Alternatives

- Use only process internal cleanup: Dismissed as there is no owner to restore the destination process
  death.
- The agent directly updates the durable file journal: Due to the order hole between write and `SendInput`
  and the burden on Windows ACL·Durability, Phase 0 is not adopted as the default plan.
- kernel driver: Since it greatly exceeds the current user-session range, it will be reviewed only when
  the results of Phase 0 prove the need.
