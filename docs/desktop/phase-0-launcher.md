# Phase 0 Native Launcher

- Status: Experimental
- Scope: Windows 11 x64 Phase 0 physical-device test
- Executable: `krasis-launcher.exe`

## Purpose

On both laptops, pair preparation, connection start, safe stop, and current execution report copy are
performed with buttons without repeatedly entering the long `agent-session` command. This launcher is not
an official tray app or installation program.

The current local package for v21 queue/disposition physical-device verification is
`dist/krasis-probe-kit-v21-queue-disposition-r2-windows-amd64.zip` created by configured one-shot intent
`krasis_probe_kit_package_v21_queue_disposition_r2`. This file is not a code-signed release. Copy the same
ZIP to both laptops and unzip it to a new folder. Do not mix with existing v19 kit.

At startup, all distribution files, including `SHA256SUMS.txt`'s fixed package entry and its own
executable, are checked. If there is a missing, manifest drift, or hash mismatch, the pair and connect
buttons are locked. `launcher-config.json`, `reports`, and `secrets` created after execution are not
subject to distribution checksum, so they do not block the next execution. This check is not a code
signature that prevents cases where the manifest and artifact are replaced together.

`HP15 IP` on the first run is empty. A specific home/study cafe address is not entered as a default in the
repository or distribution, and saving settings, creating a pair, and starting a connection will fail
until the user enters the actual LAN IP of the current listener.

## Possession border

- `krasis-launcher.exe` only owns role, address, relative path settings and child process life.
- The actual hook, input suppression/forwarding/injection, mTLS, lease, crash guard and aggregate report
  are still owned by `krasis-lab.exe`.
- The launcher starts `krasis-lab.exe` as a hidden child process, but does not force it to terminate.
  `Safe stop` and closing the window create a stop file dedicated to the current run and wait for the
  existing agent to cleanup.
- Only one pair preparation or agent session is executed at a time.

## Button Action

- `Save settings`: Replace `launcher-config.json` next to executable. Private key or report contents are
  not saved.
- `Create new pair`: Create a new short-term credential pair in the listener, protect and trust the
  listener, and then open the `connector` directory to copy with Explorer. If `secrets` does not exist in
  the newly released kit, the launcher creates it first and locks it with an ACL dedicated to the current
  Windows user and `SYSTEM`. The actual `pair-*` directory is created exclusively by CLI.
- `Prepare connector`: Lock the connector directory copied by the user back to the current Windows user
  and register the peer in the trust store.
- `Start connection`: Start a bounded session after fixing the new agent/guard report with timestamp and
  stop-file path. Do not overwrite existing reports. If the credential chain is not valid by the end of
  the set execution time, a `credential_lifetime_insufficient` report will be left and the connection will
  not be made, so prepare a new pair.
- `Safe stop`: Request stop-file cancellation instead of process kill. No other work can be started before
  the child is cleaned up.
- `Copy report`: Only the agent/guard JSON actually created by this launcher execution is copied to the
  clipboard as a single `krasis.launcher.report-bundle/v1` object. Do not enter file path or credential.
- `Open folder`: Open the set report directory with Explorer.

## Failure and recovery

Even if the launcher terminates abnormally, `krasis-lab.exe`'s lifecycle owner and crash guard are
responsible for safety convergence. When the launcher window is closed normally, it requests a stop-file
and waits for the child to terminate. If stop-file creation fails, an error is displayed without closing
the window. Even if the child exit code is not 0, if both agent and guard report exist, open the copy
button to preserve evidence of failure.

Restarting the launcher does not automatically select the previous run report. Rather than mistaking old
reports for up-to-date results, choose to explicitly forward them in Explorer. If the launcher binary
itself does not start, you can return to the manual CLI procedure from the same kit.

## Clean up after the experiment is over

1. Verify that the current run in both launchers is terminated and `Safe stop` is no longer active.
2. Save the necessary agent/guard report with `Copy report` or Explorer. Failure reports are not deleted
   until the cause analysis is completed.
3. If this pair is no longer needed, delete the corresponding `secrets/pair-*` or copied role directory
   from both HP15 and gram13. 24 time certificate expires and `trust revoke` does not delete the private
   key file.
4. After the report analysis is completed, the user can delete the `reports` directory of each kit. The
   launcher does not automatically cleanup because it cannot know the usage status of other equipment and
   whether evidence is preserved.

## What we don't offer yet

- Installation, code signing, tray residency, auto-start and auto-update
- Automatically change firewall rules
- Automatic transfer of credentials or device discovery
- Batch automatic deletion and secure deletion of credential·report
- Three or more, multiple monitors and arbitrary topologies
- report upload, telemetry or cloud account
