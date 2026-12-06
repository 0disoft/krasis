# ADR 0035: Use product device identities and mutual confirmation for pairing

- Status: Accepted
- Decision date: 2026-09-01
- Scope: product device identity, pairing ceremony, trust lifecycle
- Related ADR: `0006-persistent-trust-store.md`, `0032-live-trust-authorization-and-certificate-validity.md`

## Context

The role-specific certificate of Phase 0 is a 24 time experiment asset, and is a procedure where one
device creates a bundle and copies it to the other device. This procedure cannot be reused for product
pairing because it does not possess long-term identity per installation, verification of both users,
replacement equipment, and key rotation.

## Decision

- The product data root in the current user range is `%LOCALAPPDATA%\Krasis`. Place `identity`, `trust`,
  and `diagnostics` in a separate data class directory.
- The product root, identity directory, identity document and lock use a protected DACL that only allows
  the current user and `SYSTEM`. If the existing root's ACL is loose or the path is reparse-backed, it
  fails without automatic correction.
- The device identity for each installation is Ed25519 key pair and monotonically increasing `generation`.
  The private key is stored only within `identity\identity.json` and is not exported to UI, CLI, report,
  or pairing payload. The general state API returns only schema, SHA-256 public-key fingerprint,
  generation, and creation time.
- Device identity does not have automatic expiration. Atomic replacement of new key and next generation
  due to suspected exposure, equipment transfer/loss, ACL failure, password policy change, or explicit
  user rotation.
- The transport certificate is separate from the device identity. The pairing offer and response bind each
  device public key and current transport certificate fingerprint/role into one 5 transcript.
- Both screens show the same 6 confirmation code calculated from the transcript. Both users must verify
  the correct code before each device identity signs the transcript receipt.
- Both local confirmation and verified remote receipt are required to import the remote transport
  fingerprint into the trust store. Confirmation on one side, pairing receipt on the other, expiration,
  tampering, public-key/fingerprint mismatch will be fail-closed.
- Alias and inbound-control capability modifications are performed in one trust revision. Replacement
  equipment discards existing fingerprints and registers new fingerprints at the same revision and does
  not revive existing fingerprints.
- Phase 0 credential/trust directory automatic migration is not supported. This is because if an
  experimental identity is promoted to a product identity, the source and copy range of the short-term key
  cannot be proven. Stop execution, discard both Phase 0 trusts, create a new product root on each device,
  and pair again.

## Recovery

- Corruption of identity JSON, unknown field, trailing JSON, key mismatch, oversized document, permissive
  ACL, reparse path and concurrent mutation do not fallback to an empty identity or previous key.
- After rotation, the peer trust is not automatically changed. Terminate the existing active lease with
  the management API, perform atomic replacement of the existing fingerprint and the new fingerprint on
  the other device, and start a new session.
- If equipment is lost, the existing transport fingerprint is revoked in all remaining peers and then
  replacement pairing is performed.

## Results

It separates the lifetime of long-term device identity and short-term transport credential, while fixing
the pairing approval target to the exact transport fingerprint. In return, rotation and transport renewal
are explicit operations that require confirmation of the relative equipment, and the UI and product CLI
must call this core through the local agent API of ADR 0036.

## Validation

### Implementation of product public certificate storage

After verifying the existing two-side verification, `Session.FinalizeWithCertificate` verifies whether the
fingerprint and role of the public leaf DER received by the transport adapter exactly matches the
transcript. DER does not add to offer/response/receipt. Limit product certificates to self-signed
end-entity signing certificates and reject the CA certificate.

Public DER is stored in `certificate-FINGERPRINT.der` in the protected trust directory. First complete
saving the certificate while holding the trust-store lock, and then atomically replace trust.json at the
end. Failure to save the certificate does not register the trust. Conversely, if the last trust write
fails, only an unauthorized public DER may remain, and retries only reuse the same protected bytes.
Corrupted files are not automatically overwritten.

`Store.PeerCertificate` re-verifies the fingerprint·role·revocation and certificate expiration of the
current trust upon each call. Trust is not granted simply because a certificate file exists. The returned
certificate can be used as an explicit TLS trust anchor for the peer. Do not install global CA or skip TLS
verification.

The existing fingerprint-only Finalize and trust.json formats are maintained. The product network pairing
adapter uses the FinalizeWithCertificate path and is connected to the product session runner. The
certificate of an existing fingerprint-only peer is not automatically imported or renewed.

### Replacement core with certificate

`Session.FinalizeReplacementWithCertificate` confirms both sides of the new peer and verifies the public
DER, and `Store.ReplaceWithCertificate` prepares a certificate in the same lock and records the withdrawal
of the existing fingerprint and registration of a new fingerprint as a single trust revision. If there is
no existing peer, it has been withdrawn, or a new fingerprint has already been registered, it is rejected.
A retry does not revive a revoked trust.

Certificate verification/preparation failure and interruption before final trust replacement do not change
the previous trust and connection settings. DERs remaining due to abort immediately after saving the
certificate are not authorized and can only retry with the same protected bytes. Verification errors after
the final atomic replacement may have already been committed, so the caller must recheck the current trust
rather than interpreting the failure as an unconditional rollback. Storage of both devices is not
guaranteed in one transaction.

This core replaces the existing fingerprint selected by the caller. User approval of the existing peer
selection and termination of the active session are the responsibility of the caller, and receipt of the
new peer confirmation itself does not authorize the existing fingerprint selection. Existing connection
profiles are not deleted or automatically transferred to a new fingerprint. After successful replacement,
the new peer requires separate connection settings. The partial failure recovery flow is a follow-up
operation.

listen/dial `--replace OLD_FINGERPRINT` in the product CLI is transferred to `fingerprint` in the
authenticated local API. The network adapter checks whether the existing fingerprint is currently an
active trust and the expected peer role, and fixes the target for the 5 minute operation. Input sessions
and replacement operations are mutually exclusive, and both are confirmed and saved to the replacement
core above. The existing fingerprint is not passed on to the new peer. Confirmation upon creation is a UX
pre-check, and the final withdrawal/duplicate decision is performed again within the store lock. After
creation, the target cannot be changed with another confirm request.

### Explicit local transport updates

`InspectTransport` verifies existing protected files and returns only public fingerprint, role, and
expiration information, without creating them. `RenewTransport` compares the expected existing fingerprint
within the identity lock, then verifies, protects, and stores key/certificate for each new role and
performs atomic replacement. Expiration is allowed as a reason for renewal, but damage, key mismatch,
device identity, or generation mismatch are not automatically restored. It does not change device
identity, other roles, or trust documents. Duplicate updates using the same previous fingerprint are
rejected.

CLI credential show/renew and the authenticated local API use this path. RENEW is rejected during active
sessions/pairing and is not performed even on terminated agents. You can renew one or both certificates.
Lost update responses are re-queried using SHOW and are not processed through automatic trust transfer or
re-approval.

### Re-check peers that have not changed

In general `FinalizeWithCertificate`, `ReconfirmWithCertificate` is called only when a new import ends
with `ErrPeerExists`. Verification of both receipts must be performed before this branch, and receipts
from other past ceremonies cannot be used. The existing fingerprint-only import and replacement duplicate
rejection contract is maintained.

To re-check, check whether the currently active fingerprint, role, alias, inbound permission and protected
stored DER bytes are all the same within the trust lock. It also checks validity periods and does not
recover revoked trust, corrupted or missing certificates. When successful, the existing record is returned
and the revision, creation time, permissions, and connection profile are not changed. Even if withdrawal
occurs between the initial import conflict and re-confirmation, it is rejected as currently in the lock.

If only A is updated, A reconfirms the unchanged B through normal pairing, and B specifies the existing A
fingerprint and replaces it with a new A fingerprint. Both sides need new confirmation. This path does not
provide distributed transactions, automatic retries, policy changes, or revalidation of revoked
certificates.

- Create protected default root, reject existing insecure root and reparse-backed directory
- identity create/load/atomic rotation, corruption·unknown·trailing·oversized·key mismatch rejected
- identity lock contention denied
- Same confirmation code, both local and remote receipt required, expiration and tampering refused
- Single trust revision of alias/capability update and revoke+replacement
