# ADR 0070: Separate persistent device authorization from certificate lifetime

- Status: Accepted; g263 implemented, paired reboot acceptance pending
- Decision date: 2026-10-11
- Related: ADR 0036, ADR 0069

## Decision

Once approved, a device connection is maintained until revoked by the user. Instead of newly pairing the
fingerprint of the entire certificate every month, the Ed25519 public key for each role confirmed through
pairing is used as the trust target. The fingerprint of the existing trust record and the approved DER
remain the same, so device references for settings, deployment, clipboard, and update permissions do not
change.

This path is only used for product `NewProductKeyTLSConfig` and network sources with an explicit key
anchor. The existing CA-based TLS and pairing confirmation maintain the existing certificate validity
period and verified-chain inspection. Initial pairing must be performed with a valid certificate, and
expired certificates are not used to approve new devices.

Product TLS verifies the match between TLS 1.3, no session resumption, exactly one leaf, fixed product
DNS, exact server/client role, Ed25519 key, self-signature, validity period of current time, 30 day
lifetime upper limit and approved SPKI. The client's custom verifier replaces the general chain
verification with this explicit verification. The transport session also verifies the same key anchor
separately after the handshake and returns the original pairing principal. Management HTTP requests and
input leases and rechecks the current trust/revocation/authority.

## Automatic certificate renewal

The stored role key and original certificate are verified, and if the remaining life is less than 7 days,
a certificate valid for 30 days is issued from memory with the same key. 23-day interval validity window
is used to prevent continuous reconnection and policy inquiry from arbitrarily delaying the lifetime. Even
if it runs after a long shutdown or the certificate expires before logging in, it can present a new
certificate for the current window. Actually presented expired certificates are always rejected.

The new certificate is selected in the following TLS handshake. Already authenticated connections will
continue to be used as long as the same device trust is maintained, and a new handshake will require a new
certificate. The existing monitoring and cleanup policy for peer withdrawal and trust inquiry failure is
maintained. The Protected Input lease is separately limited to a maximum of 55 minutes and the existing
expiry and heartbeat checks of the service are maintained.

Do not update user credential files or ACLs. The service also only reads existing profiles selected with
protected authorizations, so automatic renewal before login does not require permission to write user
credential files or register new certificate stores. Role key replacement is performed using the existing
explicit `credential renew` command and is distinguished from automatic renewal. That command creates a
new key, so you'll need to re-pair and re-authorize before logging in.

## Approval before logging in

The new `krasis.login-grant/v2` is saved by the administrator without expiresAt. The local transport pin
is SPKI SHA-256 and originally fixes the user identity, peer fingerprint, role, and inbound allowable
upper limit. runtime reads the current profile policy and approved keys. Disabling autostart, manual
disconnection, changing alias/role/key, revoking trust, and corrupting/pending approval will not allow the
connection. User SID·private key is not added to the diagnosis.

Existing v1 approvals retain existing expiration and certificate pins. Do not automatically promote a
time-limited approval to a permanent approval. After applying g263 on both sides, check
`krasis-install --prepare-login PEER` with each existing peer alias as an administrator and switch once.
Subsequent certificate renewals or version updates do not require repeated approval. `--disable-login`
releases both authorization schemas.

Approval execution saves the failure stage, termination result, and obtained Win32 number in
`login-configuration-latest.json` separately from the installation result. Even if stdout cannot be
collected, it can be sent to `loginConfiguration` in the new support. User SID, alias, profile path,
private key, and raw error string are not included in this diagnosis. The previous installation success
receipt is not interpreted as this approval success. Failure to save approval is not bypassed by changing
settings or deleting the installation transaction, but is handled after checking the stage and current
policy.

Starting the general management app stores the initial default settings once in `settings.json`. Atomic
no-replace saves prevent simultaneous configuration changes from being overwritten. If the existing
settings are turned off or corrupted, they will not be replaced with default values. The service's user
policy query and approver continues to request existing files and does not create files during the query.
Setting read and reconnection read failures are classified as `settings_read`·`resume_read`, and the
original file open/read errors are preserved.

## Compatibility and Verification

Since g262 cannot handle proof of the same key for a new leaf, both g263 must be applied before the update
begins. Automatic deployment first delivers the new bundle to the management channel provided by the
existing agent and completes both replacements. Approval is not predicated on successful input of
different versions. The cert pin of the initial pairing preserves the explicit confirmation results.

Reconnect after expiration 90 days, maintain the original principal in the actual TLS handshake, reject
other keys, reject expiration leaf, persistent grant roundtrip/legacy expiry, revoke current trust,
replace local key, and verify input lease for 55 minutes. The actual reboot and LogonUI input are checked
separately after both installation and approval conversions.
