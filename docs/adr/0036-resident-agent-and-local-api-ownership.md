# ADR 0036: Resident agent ownership and authenticated local API

- Status: Accepted
- Decision date: 2026-09-01
- Scope: product agent process, single instance, local API, bounded shutdown
- Related ADR: `0001-initial-architecture-boundaries.md`, `0007-windows-agent-lifecycle-owner.md`, `0034-exact-active-lease-management-revocation.md`

## Context

`krasis-lab` is an experimental CLI that runs under a time limit and explicit live-input permission, and
the launcher owns only its child processes. If the product UI or CLI directly owns the hook, peer session,
trust mutation, or `ReleaseAll`, control is split at process termination and reconnect.

## Decision

- `krasis-agent.exe` is currently the only owner of hook·transport·trust·session runner and lifecycle
  cleanup in interactive user session. UI and CLI are only local API clients.
- Acquire the `Local\Krasis-Agent-v1` Windows kernel mutex as the initial owner. If there is an existing
  owner, the second process terminates. Even if the process fails to close the handle and dies, the kernel
  object lifetime ends, so the next execution acquires a new owner without determining the stale file.
- The startup sequence is single-instance acquisition, `%LOCALAPPDATA%\Krasis` identity bootstrap, Windows
  lifecycle monitor, loopback listener, and local credential publication.
- The local API binds only to random ports of `127.0.0.1`. At the start of each process, a 256-bit bearer
  token is created and the address and token are recorded in a different protected file of
  `%LOCALAPPDATA%\Krasis\control`. Directory and file only allow the current user and `SYSTEM`.
- The request is processed only after constant-time comparison of the bearer token. The body is strict
  JSON of less than 64KiB, and unknown fields, trailing JSON, and incorrect operation-specific field
  combinations are rejected before calling the application.
- API operations are status, connect, disconnect, pair begin/confirm/cancel, trust list/revoke, topology,
  aggregate diagnostics and safe stop. The response returns only stable status/code and redacted
  projection and does not include private key, certificate body, session·lease, address, path, or internal
  error string.
- The shared session runner started with connect is a child of the agent root context, not the HTTP
  request context. UI/CLI termination does not stop the session. Only disconnect, lifecycle event and safe
  stop perform session cancellation, and if it is not terminated within 5 seconds, `shutdown_timeout` is
  left.
- The runner port is an adapter that calls the existing `internal/agent` supervisor/session core. The
  resident agent does not create a separate input/session implementation. If there is no product
  network/pairing adapter, connect and pair return `not_configured`.
- lock, suspend, resume, logoff, shutdown and display change cancel the agent root by the existing Windows
  lifecycle owner. Close the local API first, cancel/wait the shared session, and then close the monitor
  and instance handle.

## Results

Even if the UI or CLI crashes, the input cleanup owner remains alive, and stale owner recovery does not
depend on guessing the PID·timestamp file. The loopback socket itself does not prove same-user
authorization, so a protected bearer token is required. Processes that have already acquired the same user
rights are within the product trust boundary, and other Windows users or remote peers should not be able
to read the token file.

## Validation

- The second owner of the same mutex is rejected and reacquired after the unclosed subprocess terminates.
- endpoint/token DACL, loopback-only address, strict decode and cleanup
- Unauthenticated request rejection and operation dispatch
- Shared session survival after request cancellation, disconnect and safe stop cancellation
- Bounded cleanup of API, session, monitor and instance after Windows lifecycle event
- build `krasis.exe` and `krasis-agent.exe` on Windows CI

Generation 195 bounds crash-guard Close to two IPC budgets (normally four
seconds), including the disarm request. Termination errors are retained rather
than discarded. If process exit is still unconfirmed, the close failure carries
the actual exit acknowledgement. The resident agent keeps its fault latch and
rejects managed safe-stop and upgrade-stop with `guard_exit_pending` until that
acknowledgement arrives. A timeout does not count as release of ownership or
permit a replacement session. Normal guard exit and recovery behavior is unchanged.

Generation 388 keeps those caller budgets even when native Kill or pipe Close
does not return. One retirement owner retains the original process, protocol
operation and single native cleanup attempts. Process.Done continues to notify
the live monitor of process-wait completion; ExitPending.Done now acknowledges
the stronger boundary of process exit plus joined protocol, Kill and pipe-close
tasks. Managed replacement remains blocked until that full acknowledgement.
Late cleanup cannot fabricate input release or clear the existing fault latch.

Generation 389's portable-input process split adds two distinct ordinary-user children:
an input/cursor worker and an independent recovery guardian. The guardian inherits
pinned references to the exact resident and input process objects; no peer PID,
path, token or service identity grants authority. Recovery may release the held
journal only after exact input exit, including on parent death and normal disarm.
The parent coordinator retires the complete input lifetime before disarming the
guardian and exposes one combined full-retirement receipt. Either child's live
exit signal alone cannot permit a replacement. Private agent modes bind ordinary
input/recovery to a fixed Default desktop scope. productRunner selects this pair
only when the installed privileged worker is unavailable, with no native-input
fallback after child failure. The installed privileged route remains separate.
