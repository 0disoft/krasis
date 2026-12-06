# Development artifact retention

After a successful Windows build, `scripts/prune-artifacts.mjs` removes expired build artifacts. It does not install or update the app, connect devices, manage services, or delete user data.

## Scope and retention

| Path | Eligible artifacts | Default retention |
| --- | --- | --- |
| `dist/workspace/g<generation>` | Flat distribution bundle with a valid inventory and all SHA-256 hashes verified | 48 hours since creation or modification and the two newest verified bundles |
| `dist/app-setup/g<generation>` | Setup executable and generated resources with valid metadata and SHA-256 hashes | Same |
| `dist/input-installer/<revision>` | Protected Input installer and generated resources with valid metadata and SHA-256 hashes | Same |

A bundle is eligible for removal only when both creation and modification timestamps are older than 48 hours for its directory and files. If any file was recently copied or modified, keep the entire bundle. Pick the two newest builds only from bundles that pass integrity checks. A corrupt or incomplete build does not displace a known-good recovery build.

These protections override age-based expiration:

- User-pinned `g528` and known recovery builds `g535` and `g536`.
- The source's current `AgentGeneration` and bundles referenced by running processes or command lines.
- Generations and revisions in an installation's `launch/current.json`, `previous.json`, or `recovery-task.json`.
- Original installers and distribution revisions whose hashes match the Protected Input agent and input executable installed under Program Files.
- Original distribution bundles required by retained setup builds and Protected Input installers referenced by retained distributions or review builds.
- Paths explicitly supplied by the caller and additional pins in `dist/artifact-retention-pins.json`.

This policy does not remove installed applications, startup and recovery registrations, identity, trust, control, settings, diagnostics or clipboard data, virtual disks, review evidence, or unknown files. It reads `dist/review` build records to protect dependencies but does not delete that directory.

## Automatic execution

`build-workspace-update.mjs`, `build-app-setup.mjs`, and `build-input-installer.mjs` invoke cleanup after successful verification. `build-workspace.ps1` uses the same cleanup through the update builder. Nested calls and repeated builds reuse a successful result with the same policy hash for one hour. Cleanup is deferred while another build or installer is active.

Cleanup is also deferred if it cannot read execution or recovery records, or encounters a link, lock, or unknown metadata. It keeps bundles containing unexpected data. Before deletion it checks live references, state, and file hashes again and stops if the records changed. It deletes only recognized files individually and then removes empty bundle directories. It never recursively deletes a bundle or changes an installation ownership receipt. Cleanup failure emits a warning without changing a successful build's exit code or standard output.

The shared lock and last summary are stored in ignored files at `.cache/artifact-retention.lock` and `.cache/artifact-retention.json`. Reclaim a stale lock only after confirming that its owner's PID is no longer alive. This does not install a scheduled task or resident service.

## Manual use and additional pins

- Preview changes with `node scripts/prune-artifacts.mjs`.
- Apply with `node scripts/prune-artifacts.mjs --apply --force`. The `--force` flag bypasses the hourly limit only and does not override protection rules.
- Keep a specific input for the current run with an option such as `--keep=dist/workspace/g544`.

Store additional pins locally in `dist/artifact-retention-pins.json` using this format. `generations`, `revisions`, and `paths` are optional. Each revision must contain all 40 characters.

```json
{"schema":"krasis.artifact-retention-pins/v1","generations":[528],"revisions":[],"paths":[]}
```

Run `node --test scripts/prune-artifacts.test.mjs` for synthetic tests. They verify age, default pins, dependencies, the newest known-good builds, and deletion refusals for corrupt bundles, links, concurrency, changed files, and recovery records. They do not start or stop the real app or input service, or change user data.

To disable automatic cleanup, remove the builders' automatic invocation. Rebuild any expired programs from their original source. This policy does not set a hard space limit for the entire drive or count protected recovery builds and user data toward a cap.
