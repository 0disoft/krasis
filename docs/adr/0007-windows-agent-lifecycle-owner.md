# ADR 0007: Use a fail-closed Windows agent lifecycle owner

- Status: Accepted
- Decision date: 2026-07-13
- Scope: Windows session lifecycle of Phase 0 `agent-session` and future resident agents

## Context

Network and peer session cleanup were implemented, but there was no owner to directly detect Windows
sleep, wakeup, session locking/detaching/logoff, system shutdown, and display topology changes. If the
process continues to live in this state, it can resume and reuse old leases, suppression, or screen
geometry. Crash guard releases the pressed input of the destination after an abnormal termination of the
agent, but does not replace the OS lifecycle judgment of the living agent.

## Decision

- The `winlifecycle` monitor has a hidden top-level window and a dedicated OS thread message loop.
- Only events that affect safety are normalized in `WM_POWERBROADCAST`, `WM_WTSSESSION_CHANGE`,
  `WM_QUERYENDSESSION`, `WM_ENDSESSION` and `WM_DISPLAYCHANGE`.
- Among suspend, resume, session lock, console·remote disconnect, logoff, shutdown, and display change,
  the first event is a terminal transition that cancels the current agent context.
- Existing sessions are not automatically restored in resume. Discard all connections, leases, suppression
  and geometry and diagnose and rearm them again on the next explicit run.
- If the monitor terminates without an event or delivers an unknown event, it is a fail-closed runtime
  failure.
- Phase 0 process owner registers lifecycle context, connection source and crash guard only once. Upon
  termination, block new sessions, close the source, disarm crash guard after the supervisor's bounded
  cleanup is completed, and finally close the OS monitor. Redundant Closes are delivered only once to the
  actual child owner.
- Currently, the `krasis.lab.agent-session/v21` report only records monitor start and normal termination,
  normalized events, and whether explicit rearm is needed. Session id, window handle, user name and raw
  Windows messages are not logged.
- Even if the lifecycle event is successful in safe termination, Phase 0 pair evidence is not successful.
  It leaves a stable failure code, `stopReason=lifecycle_transition`, and exit `1`, and the checker
  rejects the report.

## Results

Blocks the path where a living agent continues to use old permissions and input states after changing the
OS lifecycle. Instead, even temporary display changes or locks terminate the experiment, so the user must
run it again. Secure desktop, process freeze, forced power off, and modern standby operation by firmware,
in which hidden windows do not receive Windows messages, are not proven by this decision alone and require
physical device fault-injection.
