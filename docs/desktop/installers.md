# Windows installation

- Status: the development protected-input installer is implemented. [Issue #16](https://github.com/0disoft/krasis/issues/16) tracks the remaining requirements for signed external distribution.
- References: ADR 0066, `internal/inputworker`, and `cmd/krasis-install`.

## Portable preview and protected input

The Windows preview bundle includes the management app (`krasis.exe`), the resident agent (`krasis-agent.exe`), the CLI (`krasis-cli.exe`), and the optional protected-input installer (`krasis-install.exe`). The base app runs without installation. Control of elevated Windows applications and the Windows PIN screen requires the separate protected-input installation.

The installer runs with attended administrator consent and accepts exactly one of `--install`, `--repair`, or `--remove`. The images and their SHA-256 digests are embedded. A remote manifest or IPC request cannot choose the destination or command-line arguments. The fixed protected location under Program Files is `Krasis\Input`. The installer places the agent, input service, and `INPUT-INSTALL.json` there and manages the `KrasisInput` service. It is not the whole-app installer or uninstaller.

The install transaction stages, stops, replaces, starts, and commits the service, or restores the previous installation on failure. The checkpoint and final receipt identify the phase, bounded Win32 error, and rollback outcome. An uncertain rollback is reported as `recovery_required`, not as success. Repair can recover a verified stopped service. None of these commands deletes user data.

The unprivileged management app chooses the protected agent only when the installed image matches the current bundle. The agent and SYSTEM service verify the fixed images, service configuration, actual pipe peer, console session, and a fresh lease for an authorized mTLS peer. A running service alone does not authorize remote input. Ambiguous input acknowledgement does not permit replay or switching backends.

If a previously verified protected installation no longer matches a new bundle, g140 and later use the matching installer before launching the new agent. First-time installation remains a local action in the app. The management app stays unprivileged. Protected images can be changed only after Windows administrator consent on that PC. The app checks the installer and embedded agent revisions and digests, and holds file and directory pins during use.

A `safe_stop_requested` receipt is not proof that the prior agent exited. Check the relevant process handles and single-instance lease before upgrade, avoid overlapping UI restart with installation, and close observation handles before replacing files. Do not install if process exit cannot be confirmed. The installer retains ownership of verified service stop and recovery. On PowerShell, an empty `ExitCode` after `Start-Process -Wait` is inconclusive. Use the process object's `WaitForExit()` and `Refresh()`, then compare the exit code and the new transaction receipt. Do not rerun an installer that is still active. See the [g426 repair record](../experiments/results/2026-10-21-issue-16-process-exit-repair.md).

Confirm the installed agent digest and service readiness as well as the installer's exit status. If the user cancels or a stopped installer has definitively failed, ordinary input may remain available without automatically repeating the elevation prompt. An unknown result blocks both a new agent launch and another install attempt. Only the installer recovers its transaction. Deleting its journal or independently starting the service is not a recovery path. A matching SHA-256 digest is not an Authenticode signature.

## Verification boundaries

If PIN-screen control is missing after updating, first check the protected-input installer from the same bundle. An applied app update, a successful protected-input installation, selection of the protected backend, and actual PIN-screen control are separate results. g138 displays the ordinary-input fallback in its connection UI. See the [g138 recovery procedure](../experiments/requests/2026-10-03-g138-pin-recovery.md) and [observed result](../experiments/results/2026-10-03-g138-b-pin-recovery.md).

The g116–g118 and g138 two-device reports observed Escape and a mouse click dismissing the remote PIN screen with a matching protected agent and service. They did not test entering a PIN value, establish latency targets, or establish support for every Windows hardware and failure combination.

## Separate per-user full-app installer

The development `KrasisSetup-g234.exe` is a separate installer that embeds a verified distribution bundle. It installs into a new folder below `%LOCALAPPDATA%\Krasis\app` and registers Start menu and per-user installed-app entries. Same-version repair validates a replacement folder instead of overwriting the old images in place. The portable bundle and optional protected-input installer remain available separately.

Before uninstalling, stop the app and agent. If protected input is installed, remove it through its local installer with Windows administrator consent. Uninstallation removes only the fixed paths in its installation receipt, preserves pairing data, settings, and diagnostics, and reports the final outcome from a worker outside the install path. It stops if process or file ownership is uncertain. An accepted uninstall request is not a successful removal.

`scripts/build-app-setup.mjs` builds the installer. The read-only `--verify --json` path checks the embedded package. Installation, repair, and removal on actual user accounts remain separate checks.

g235 fixed a Windows file-sharing conflict between a directory handle with DELETE access and Go's `os.OpenRoot`. It verifies the restricted ACL, uses an observation handle without DELETE access, and covers staging and receipt replacement in the first-install and repair paths. Native testing confirmed install, same-version repair, Start menu and per-user entries, and preservation of identity and trust. A console selection could stall JSON output during protected-input removal, leaving the whole-app uninstall unconfirmed after the 150-second wait. g236 hides the console when the app invokes its protected-input installer, without dropping administrator consent or process and install verification.

## Remaining release work

[Issue #16](https://github.com/0disoft/krasis/issues/16) tracks Authenticode signing and verification, reproducible signing candidates and SBOMs, setup and repair behavior, minimum firewall rule ownership and removal, optional data cleanup, and failure and recovery tests on supported Windows hardware. Code checks, user-observed two-device outcomes, and production release approval are not interchangeable.
