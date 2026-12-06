# Security Baseline

- Status: Draft

## Contract

Security baseline covers authentication, authorization, tenant boundaries, input validation, output validation, secrets, external integrations, logs, and security blockers.

## Required Evidence

- Phase 0 source of truth: `docs/product/02-spec.md`, `docs/security/desktop-security.md`,
  `docs/engineering/08-threat-model.md`, `docs/adr/0003-ordered-peer-transport.md`,
  `docs/adr/0004-phase-0-crash-guard.md`, `docs/adr/0006-persistent-trust-store.md`,
  `docs/adr/0032-live-trust-authorization-and-certificate-validity.md`
- Owner: UNASSIGNED
- Merge-blocking validation: VALIDATION.md
- Related checklist: CHECKLIST.md

## Enforced Phase 0 Baseline

- Peer transport requires TLS 1.3 mutual authentication and the `krasis/1` ALPN. It does not fall back to the system trust roots.
- For inbound control, the protected trust store checks certificate fingerprint, role, explicit capability, and revocation status. A reload error fails closed instead of falling back to an old allowlist.
- Role-specific private keys and the trust store use a protected DACL restricted to the current Windows user and `SYSTEM`. Before loading, validate the file type and reject reparse paths.
- Crash guard IPC and reports allow normalized pressed tokens or aggregate counters only. Raw keys, typed text, pointer coordinates or trajectories, clipboard contents, and screen contents are prohibited.
- Report output does not overwrite existing files and rejects symlinks and Windows reparse points in parent paths.
- Certificate expiration prevents new handshakes and credential loads but does not automatically erase private keys on disk. See [Desktop local data](../desktop/local-data.md) for Phase 0 deletion responsibilities.

## Deferred Product Decisions

At the time of this Phase 0 baseline, product pairing approval UI, installer ACLs, code signing, update trust, firewall rules, elevation, and administrative revocation of an active lease remained `UNDECIDED`. Do not treat the Phase 0 baseline as a product support contract.

## Review Blockers

- A change bypasses the source of truth.
- A change weakens validation or hides skipped checks.
- A change lacks failure, recovery, security, performance, or test evidence where relevant.
- A change persists raw input, credentials, private keys, certificate fingerprints or local paths in aggregate reports.
- A change treats certificate expiry as proof that credential files were erased.
