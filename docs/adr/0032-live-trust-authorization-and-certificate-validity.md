# ADR 0032: Live Trust Authorization and Certificate Validity

- Status: Accepted
- Decision date: 2026-07-20
- Scope: Phase 0 peer credential load, bounded session lifetime and inbound lease authorization
- Replacement: Determination of immutable grant snapshot at process start of ADR 0006

## Context

ADR 0006 read the trust store once when `agent-session` started and reused the same authorizer for all
reconnections and leases. Even if a separate `trust revoke` process increased the store revision, the
already running agent did not see the disposal until the next process started. TLS handshake checks the
certificate validity period, but credential load and `trust import` do not explicitly reject expired or
unopened certificates before handshake.

## Decision

- `agent-session` reads the trust store strictly at startup, causing initial policy errors to fail early.
- Each inbound `LeaseRequest` authorization again strictly reads the same protected trust store and
  evaluates the fingerprint, role, and revision of `allowInboundControl` and `revokedAt`.
- Lock contention in reload, DACL·reparse verification, decode, schema, or policy assembly errors
  fail-close the corresponding lease authorization without reusing allowlist.
- reload only exists on the lease control path. Do not include file I/O in the keyboard, pointer, button,
  wheel and heartbeat fast paths.
- A lease that has already been approved and is active is not terminated asynchronously by the store file
  watcher. Disposal is applied from the next inbound lease authorization, and the active lease forced
  termination UX is left to the official product pairing and management decision.
- Identity load and peer certificate load of `trust import` explicitly fail if the current time is earlier
  than certificate `NotBefore` or later than `NotAfter`. The standard chain·hostname·period verification
  of TLS handshake remains the same.
- `agent-session` does not start listener, dialer and live input sessions if the identity is not valid by
  the requested bounded execution end time. It also checks again between crash guard and input adapter
  preparation and uses the same end time as the run context deadline, disallowing reconnection after
  expiration due to preparation delay.
- Phase 0 does not automatically extend the certificate life or renew it during execution. If the
  remaining life is insufficient, the recovery procedure is to create a new pair.
- The certificate expiration time is not replicated in trust store v1. An expired certificate cannot be
  used in TLS and load, and the new certificate has a different fingerprint, so the existing record does
  not accept the new identity.

## Results

Fingerprints discarded during execution are not re-accepted in subsequent leases of the same agent
process. In return, for each inbound lease, a small protection file is read and a process lock is
acquired. At the same time, if a management mutation is in progress, the lease can be safely denied or the
session terminated. There is still no management channel to immediately terminate an active lease. If the
remaining certificate life is shorter than the requested execution, it terminates early with
`credential_lifetime_insufficient`, thereby preserving the cause of the need to create a new pair instead
of an unclear reconnect failure due to expiration during the experiment.

## Validation

- After approving an active record in the same authorizer instance, document disposal is reflected and
  then the lease is rejected.
- fail-closed behavior that does not reuse existing allowlist when trust store reload fails
- Reject loads before and after the expiration date of identity and trusted peer certificates
- Allow end time exactly equal to identity `NotAfter`, reject end time after that.
- Existing credential load and mTLS verification regression within validity period
