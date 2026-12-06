# ADR 0002: Return input control to LOCAL on failure

- Status: Accepted
- Owner: cherr

## Context

The biggest risk in network input sharing is not a lack of functionality, but the source input staying
suppressed or leaving a key held on the destination. Failure paths determine the reliability of a product
more than normal paths.

## Decision

- Source input is not suppressed until destination preparation is confirmed.
- There is only one active control lease, tied to the session and epoch.
- Revoke the existing lease on disconnect, suspend, lock, process exit, or inconsistent state.
- Both sides run `ReleaseAll` to the extent possible and return to `LOCAL`.
- Reconnection is a new session and does not resume existing leases or uncertain inputs.
- Physical local input of destination takes precedence over remote input.

## Consequences

It allows for failures where some input is not delivered, but does not allow for failures that lock the
user out of input or replay uncertain input. This contract applies to state models, protocols, Windows adapters, diagnostics, and tests.

## Validation

In Phase 0, verify forced process termination, network loss, suspend, lock, and synthetic input reentry
on the target hardware. Set delays and repetition counts after measurement.
