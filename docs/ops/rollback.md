# Rollback and emergency disable

- Status: Active policy
- Primary owner: release owner named in the release manifest
- Incident policy: `docs/ops/service-levels.md`

## Rollback triggers

Rollback begins immediately for a safety or security incident, failed cleanup, stale active lease, held input, unreleased suppression, unauthorized peer control, credential compromise, corrupted local data, signature or checksum mismatch, installer or repair failure, or a regression that cannot be bounded to an unsupported feature.

Compatibility and performance defects trigger rollback when disabling the affected input path cannot restore the documented safe boundary.

## First action

Preserve local input before preserving diagnostics or application state.

1. Use the local emergency-release action on the affected device.
2. Stop new input transfer and close the peer connection.
3. Verify source suppression is disabled.
4. Attempt `ReleaseAll` on the destination and verify both sides report `LOCAL` or an explicit fault.
5. Stop the resident agent on both devices. Do not restart into the same active session.

When the UI or management API is unavailable, terminate the signed Krasis process through Windows and keep the peer offline. Do not disable input devices, Windows security controls, or the firewall to recover Krasis.

## Emergency disable

After local input is safe:

1. Disable Krasis startup for the affected candidate.
2. Revoke the peer identity on every reachable trusted device.
3. Remove only the firewall rule owned by the Krasis installer for that executable, port, and profile.
4. Quarantine the candidate installer and binaries by digest so they cannot be redistributed.
5. Preserve one redacted aggregate diagnostic bundle and the release manifest when safe to do so.

If a private device identity may be exposed, revocation is mandatory and re-pairing uses a new identity. Renaming the peer or deleting a UI entry is not revocation.

## Recovery setup at generation N+1

The Windows setup rejects a generation older than the launch record or the app
installation receipt. Setup can write the receipt before launch registration
finishes, so the previous setup can be ineligible even when the last successful
launch still reports the previous generation.

1. Stop rollout. Set `N` to the highest generation already issued for the rollout
   or installed or running on any affected PC. Read both
   `%LOCALAPPDATA%\Krasis\app\installation.json` and
   `%LOCALAPPDATA%\Krasis\launch\current.json` when present. Use the release or
   deployment records to account for issued artifacts and reserve the unused
   generation `N+1`. Preserve the receipts and launch records.
2. Identify the last known-good full source commit from its verified build
   manifest and test evidence. Confirm it can read the current persistent state
   and retains the security fixes required for the affected devices. If either
   condition fails, use a compatible forward fix. Check out the known-good commit
   in a fresh worktree, set `AgentGeneration` in `internal/localapi/runtime.go`
   to `N+1`, and commit the change there to give the rebuild its own revision.
3. From that clean commit on Windows, use the Go toolchain selected by that
   checkout and the packaging prerequisites in
   [Krasis development](../../DEVELOPMENT.md). Make `llvm-rc.exe` and
   `llvm-cvtres.exe` available through `KRASIS_LLVM_BIN` or the builder's
   default tool directory. On a fresh checkout, the
   [portable LLVM setup script](../../scripts/setup-race-toolchain.ps1) can
   populate that default directory. Build the Workspace bundle and setup together.

   ```powershell
   $ErrorActionPreference = 'Stop'
   $PSNativeCommandUseErrorActionPreference = $true
   $env:GOMODCACHE = Join-Path (Get-Location) '.cache/go-mod'
   go mod download
   npm.cmd --prefix frontend ci --no-audit --no-fund
   ./scripts/build-workspace.ps1
   node scripts/build-app-setup.mjs
   ```

   The Workspace builder compiles the management app, agent, CLI, and protected
   input installer with its embedded agent and service. Keep them together from
   that revision. Verify `dist/app-setup/g<N+1>/KrasisSetup-g<N+1>.exe` with
   `--verify --json` and require exit code 0 and state `verified`. Check that the
   Workspace and setup build records agree on generation and revision, and
   compare the setup's SHA-256 against `SHA256SUMS.txt`. Record the rejected
   generation, the known-good source revision, the new commit, and the new
   artifact hash. Use the existing signing and release gates for signed
   distribution. A local unsigned candidate is for local validation only.
4. Perform the safety shutdown above and confirm the affected app and agent
   processes have exited. Run the verified `N+1` setup on each affected PC
   through the normal local install flow. On devices with protected input,
   complete the normal local administrator confirmation to update it from the
   same build. Stop if shutdown, installation, or protected service retirement
   is unconfirmed. Preserve the existing install records and let the installer
   own file replacement and service recovery.

Reconnect only after both sides are ready. Start a new authenticated session
with fresh lease and sequence state. Re-pair when identity compatibility is
uncertain.

## Local-data compatibility

Krasis has no product database. Rollback concerns product configuration, device identity, trust records, reports, and caches.

A candidate that changes a persistent schema must declare whether the
known-good source can read it. If backward compatibility is unproven, use a
higher-generation forward fix that supports the current schema. Any required
product-data reset is a separate incident decision. Revoke the affected
identity, export only redacted diagnostics, remove incompatible data through
the documented deletion path, and pair again after installing the recovery
build.

Caches and generated output may be deleted. Private keys, trust records, and reports are never copied into build directories or an installer during rollback.

## Verification

Rollback is complete only when:

1. No Krasis process from the rejected candidate is running.
2. No Krasis-owned startup entry or firewall rule for the rejected candidate remains.
3. Both devices start in `LOCAL` with no suppression or held input.
4. Installation and launch records, the running UI and agent, and installed
   protected input where applicable agree with the recovery build. Startup and
   recovery registrations select the new image, saved settings are preserved,
   and recorded hashes and required signatures match.
5. A newly authenticated session starts with a new lease and sequence.
6. Revoked or expired identities remain unable to connect.
7. The incident record contains no raw input, credential material, addresses, usernames, or private paths.

## Forward fix

A forward fix requires a new commit, signed immutable candidate, focused regression for the trigger, the full required Windows check, and every release gate affected by the incident. Reusing the rejected version or replacing its bytes is forbidden.
