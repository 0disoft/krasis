# ADR 0001: Separate the resident agent from UI projections

- Status: Accepted
- Owner: cherr

## Context

Input processing in Krasis must be decoupled from GUI lifetimes, renderer stops, or frontend tool changes.
An unexpected exit is a safety issue if it leaves the user without local input.

## Decision

- A resident Go agent running in the user session owns input, connection, identity, control, and recovery.
- CLI and GUI are projections that use the agent's local API. The current product GUI is Go/Win32.
- The domain and application layers depend on neither Win32 nor a UI framework.
- The initial repository is maintained as a private monorepo and a single Go module.
- The original MVP does not include Windows services.

## Consequences

2026-09-14 Summary: Continue to use the native product GUI that has already been implemented at user
request. Rewriting to Wails/Svelte itself is not considered a completion condition. The original
agent/projection ownership boundaries are maintained, and remaining user features such as tray, settings,
and accessibility are tracked in issue #15.

The input safety contract is maintained even if the UI is replaced or closed. Instead, you must explicitly
manage the version contract and single instance lifecycle between agent, local API, and projection.

## Deferred

ADR 0004 defines the Phase 0 lab crash guard process and IPC ordering. Decisions about the official
product's process count, installation scope, single-instance ownership, and update boundaries are deferred
until after Phase 0.
