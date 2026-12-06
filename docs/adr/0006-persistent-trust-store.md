# ADR 0006: Persistent peer trust store

- Status: Accepted
- Decision date: 2026-07-13
- Scope: Phase 0 CLI trust persistence and future product pairing storage boundary

## Context

`agent-session` used only the process-local grant created in `peer.pem`. Fingerprint, role, inbound
control permissions and disposal status were checked, but no approval or disposal remained after
restarting the process. Since control rights cannot be granted simply because the certificate is issued by
a CA, user trust for each peer must remain as a durable authority.

## Decision

- The trust store schema is `krasis.trust-store/v1` JSON document.
- The store directory only owns `trust.json` and persistent `.trust.lock`.
- The record stores only the certificate SHA-256 fingerprint, EKU-based role, user alias,
  `allowInboundControl`, creation time, and optional destruction time.
- The original text of the certificate, private key, address, session·epoch·lease, and raw input are not
  stored.
- Unknown field, trailing JSON, duplicate fingerprint, incorrect alias/role/time, exceeding 1MiB, and
  schema mismatch are all fail-closed. Silently replace corrupted stores with an empty allowlist or do not
  automatically repair them.
- Mutation increases revision within a non-blocking exclusive lock between processes, flushes limited
  temporary files in the same directory, and then atomic replaces them. Windows replace uses
  write-through.
- The Windows store's parent directory, store directory, lock, and document use a protected DACL that only
  allows the current user and `SYSTEM`, and verify the DACL and reparse path before loading.
- `trust import` uses `peer.pem` as fingerprint/role input, but does not replicate the original
  certificate text to the store. Re-registration of the same fingerprint and resurrection of a discarded
  fingerprint are rejected.
- `trust revoke` records the disposal time without deleting the record.
- The immutable grant snapshot decision at the start of `agent-session` is replaced by ADR 0032. Store
  format, mutation atomicity, fingerprint, role, capability, and discard record decisions remain in this
  ADR.

## Results

The advantage is that authorization and disposal remain even after restart and runtime authorization is
separated from file I/O. The downside is that there is no official user approval UI, key rotation, alias
change, backup/migration UX, and product default data directory yet. In Phase 0, only explicit
`--store DIRECTORY` is used.

## Validation

- import, list, revoke, duplicate and repeated revoke
- fail-closed load of corrupt·unknown·trailing·oversized JSON
- Denies permissive directory and lock contention
- After atomic replace, revision persistence and temporary file cleanup
- Assemble runtime grant snapshot from store record
