# Product pairing flow

- Status: Active contract for mutual-confirmation pairing
- Decision: [ADR 0035](../adr/0035-product-identity-and-mutual-pairing.md)
- For the current desktop setup flow, see the [quick start](../../README.md).

## Pairing a new device

1. Each Windows resident agent opens its device identity from `%LOCALAPPDATA%\Krasis\identity`. On first launch, it creates a protected product root and generation 1 identity.
2. One device creates a five-minute pairing offer and the other responds. The payload contains the public identity, current transport fingerprint, and role. It does not include private keys or certificate bodies.
3. Both screens show the same six-digit code, the alias the user can choose, and the permission to receive input.
4. The user confirms the code on both devices. One-sided confirmation or timeout does not establish trust.
5. After verifying both signed receipts, each device records the other's transport fingerprint in its own trust store.
6. A separate action connects the devices after trust is saved. Successful pairing does not automatically initiate active input control.

## Pairing from the Windows CLI

Run the resident agent on both Windows devices. Replace `A_PRIVATE_IP`, `PAIR_PORT`, `CONTROL_PORT`, `OWN_JOB_ID`, and `CODE` with actual values. Choose the ports explicitly. These commands do not change the firewall. This flow supports one active display per device.

1. On A, run `krasis pair listen B A_PRIVATE_IP:PAIR_PORT --allow-inbound-control`.
2. On B, run `krasis pair dial A A_PRIVATE_IP:PAIR_PORT --allow-inbound-control`.
3. On each device, run `krasis pair status OWN_JOB_ID` with the job ID returned **on that device**. When both report `confirmation_required`, compare the six-digit codes in person.
4. If the codes match, run `krasis pair confirm OWN_JOB_ID CODE` on each device. If they do not, stop with `krasis pair cancel OWN_JOB_ID`. Do not give another person the code or job ID to approve on your behalf. Check that both report `pairing_completed`.
5. On A, run `krasis connection set B A_PRIVATE_IP:CONTROL_PORT RIGHT`. On B, run `krasis connection set A A_PRIVATE_IP:CONTROL_PORT LEFT`. This puts B to A's right. A listens and B connects to A.
6. Run `krasis connect B` on A and `krasis connect A` on B. Verify with `krasis status`. To end the connection, run `krasis disconnect` on both devices.

Supply exactly one of `--allow-inbound-control` or `--deny-inbound-control` to listen or dial. Denying inbound control only means this device will not receive input from the peer. It neither changes the peer's permissions nor grants outbound control. If both devices deny inbound control, TLS can connect but neither device accepts remote input. Supplying both, repeating an option, or omitting both is a usage error. Put `--replace` after the control option when needed. For example, `krasis pair listen B A_PRIVATE_IP:PAIR_PORT --deny-inbound-control`.

The pairing TLS channel does not carry input. The initial certificate is trusted only after both users confirm the code and both signed receipts verify. Input uses a separate mutual TLS connection that verifies the certificate chain, names, and fingerprints. Pairing jobs expire after five minutes. Failure never grants trust or retries automatically.

One device can save trust while the other fails. If results differ, do not connect until you check both devices as described below. A fresh mutual confirmation may preserve existing trust for an unchanged peer certificate. This is not automatic recovery. The old fingerprint, role, alias, inbound-control permission, and protected certificate must all match. Reject revoked, expired, damaged or missing records, as well as policy differences. Preservation changes neither the trust revision nor the connection settings.

### Partial failure or lost response

`pairing_completed` means the device you queried saved trust locally. The wire protocol does not confirm the other side's save. Check each device using its own job ID.

- `confirmation_submitted` or `confirmation_already_submitted` only means approval was submitted. If the confirm response is lost, run `pair status OWN_JOB_ID` on the same job rather than starting a new one.
- `pairing_failed`, `pairing_expired`, or `pairing_cancelled` means the job did not attempt a final local write. Existing trust may still be present, and the peer may have saved trust.
- `pairing_commit_uncertain` means the final local save call failed. It does not distinguish rejection before the write from a failure during the write. Do not assume nothing was saved or retry automatically.
- If both report `pairing_completed`, confirm the jobs refer to the same pairing and then follow the connection steps.

After failure, uncertainty, or inconsistent results, use `trust list` and `credential show ROLE` on both devices and compare fingerprints, roles, aliases, permissions, and revocation. Do not guess which record to revoke or replace if you cannot tell existing trust from newly added trust. Starting a new job or restarting the agent may clear the old job status. `pairing_not_found` does not prove that trust was never saved. If the initial response and job ID were lost, the same rule applies. Stop pairing on both devices and inspect persistent trust first.

To undo a partial success, explicitly revoke only the exact fingerprint approved by that operation. A revoked certificate cannot simply be approved again. Repeating the command is not a recovery method. If necessary, explicitly renew the affected device's local certificate and follow the replacement and renewal steps below. If the old fingerprint is already revoked on a device, do not use `--replace` there. There is no automatic approval, revocation, or retry.

### Replace an existing device

Run `krasis disconnect` on both devices. On the device whose trust needs to change, find the old fingerprint using `krasis trust list`, then append `--replace OLD_FINGERPRINT` to the new pairing command. For example, `krasis pair listen NEW_ALIAS IP:PORT --allow-inbound-control --replace OLD_FINGERPRINT`. The same option works with `pair dial`. Keep the option order shown here.

The old fingerprint must be in the local trust list of the device running this command. A new device without existing trust uses the ordinary listen or dial command. Compare the codes in person, confirm on both sides, and check both statuses. Successful replacement revokes the old device's fingerprint. It does not transfer its connection settings to the new fingerprint. Run `connection set` again for the new alias.

A revoked or missing fingerprint cannot be replaced. Neither can a fingerprint with the opposite listener or connector role. If someone revokes the old fingerprint while confirmation is pending, the final save fails. This operation replaces a peer with a different certificate. It does not reapprove a revoked certificate or renew the local certificate. After a partial success, inspect trust on both sides again.

### Renew a local certificate

Transport certificates last 30 days and do not renew automatically in this flow. `krasis credential show LISTENER` and `krasis credential show CONNECTOR` report the current fingerprint, role, and expiration without creating a certificate.

Run `krasis credential renew ROLE EXPECTED_LOCAL_FINGERPRINT` to renew it, with `LISTENER` or `CONNECTOR` as the role and the fingerprint from the **local** show result. Expired certificates can be renewed. Damaged certificates or certificates with a changed device identity are not overwritten. Renewal does not update peer trust.

Either or both devices can renew. If A is the listener, B is the connector, and only A renews:

1. End connections and pairing jobs on both devices. Note the existing settings and each role's old fingerprint.
2. Renew the listener certificate on A. Leave B's certificate unchanged.
3. A uses ordinary `pair listen ...` with B's existing alias and permissions. B uses `pair dial ... --replace A_OLD_FINGERPRINT`. Follow the full command syntax and mutual confirmation above.
4. Confirm both jobs completed. A retains its settings for B. Run `connection set` again on B for the new trust record for A. If both devices renewed, both need `--replace` with the peer's old fingerprint and both need `connection set`.

Do not specify `--replace` for an unchanged peer. Mutual confirmation is still required. Ordinary reconfirmation preserves current trust and does not restore revoked privileges. Reconfirm with `--deny-inbound-control` for an existing false permission and `--allow-inbound-control` for an existing true permission. You cannot change the existing permission by reconfirming with the opposite option. Other peers trusting the same role certificate also lose their connection and must update trust separately. If a renewal response is lost, query the fingerprint again with `show`. Retrying with the old fingerprint cannot rotate the certificate a second time.

The 250 ms heartbeat interval, two-second peer timeout, and 32 px rearm distance are initial settings, not physical-device latency guarantees. Local tests cover CLI pairing and TLS connections, not input between two physical PCs, the secure desktop, or elevated apps.

## Change a name or permission

Alias and inbound-control changes target the active fingerprint at the same trust revision. Removal of a capability applies at the next lease authorization. Before changing it, use the authenticated management API to end the exact active lease.

## Rotation and replacement

Suspected key exposure, device loss or transfer, and explicit rotation require a new generation. On peers, revoking the old transport fingerprint and registering the new one is one atomic replacement. Renaming an alias or deleting local files does not revoke trust.

## Phase 0 credentials

Do not import `krasis-lab peer-credentials` bundles or manually managed trust directories automatically. Stop both lab processes, confirm there is no active control, revoke the old fingerprints, and remove the experimental secret directories. Create fresh product identities and pairing. Do not use a sync drive or shared folder for migration.
