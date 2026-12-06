# ADR 0026: Keep the Phase 0 native launcher separate from the input agent

- Status: Accepted
- Owner: cherr
- Scope: Windows Phase 0 running UX, child lifecycle, local config and report clipboard
- Relationship: Separate agent/projection from ADR 0001 and maintain the lifecycle owner of ADR 0007.

## Context

Actual S-A/S-B verification requires long PowerShell commands, credential paths for each role, and a
different report name each time. Repeated entries resulted in incorrect folders, expired credentials,
overwriting the same report, and copying JSON from other runs. However, for convenience reasons, if the
Wails/Svelte or GUI event loop is raised to the hook·network·lease owner, the already verified agent
safety boundary is shaken again.

## Decision

- The Phase 0 kit includes a separate Windows GUI `krasis-launcher.exe` that uses only the standard
  library.
- The launcher starts the `krasis-lab.exe agent-session` child without participating in the real-time
  input path. Hook, suppression, mapping, transport, injection, lease and crash guard owner do not change.
- Child runs as a hidden process without a console. The launcher does not use `Process.Kill`. It creates
  only the pre-verified `--stop-file` in the same report directory as the current run and waits for the
  agent's context cancellation, `ReleaseAll`, guard disarm, and report flush.
- The config is strict JSON `krasis.launcher.config/v1` next to executable. Unknown fields, absolute
  paths, parent traversal, invalid role/alias/edge and durations less than 1 second are rejected. The
  private key and report body are not included in the config.
- The launcher verifies the correct package manifest and lab, launcher, helper, runbook, and build
  metadata hash of `SHA256SUMS.txt` before reading the config or credentials. If there is a mismatch, the
  child execution button is locked to fail-closed. The runtime-owned config/report/secret directory is not
  a checksum entry, and external origin authenticity is separate.
- The launcher binds the exact agent/guard/stop path created at startup in memory. `Copy report` does not
  search the newest file in the directory, but only merges these two bounded JSON objects into
  `krasis.launcher.report-bundle/v1`.
- Pair preparation sequentially calls CLI's exclusive output, DACL protection, and trust import. The
  listener only shows the connector directory to Explorer and does not automatically transmit or replicate
  the entire bundle.
- Only one child operation is allowed at a time. If the agent session is running during GUI close, safety
  stop is requested and the window is closed after child completion.

## Results

Users do not need to retype PowerShell commands during normal experiments. The CLI can still run
independently and is a manual fallback in case of launcher failure. Even if the GUI stops or terminates,
the agent/crash guard safety model is not bypassed.

Raw input, coordinates, credentials and local paths are not added to the report clipboard. On the other
hand, since the clipboard itself can be read by other local processes, the UX that overwrites other
sensitive content after the user passes it to an external AI is designed separately at the official
product stage.

## Alternatives

- PowerShell shortcut or `.cmd`: Reduces the number of initial clicks, but role/path is rejected because
  verification, accurate report tracking, and secure status display are weak and Windows-only persistent
  scripts are increased.
- Immediate introduction of Wails v3 + Svelte: Although it is an official tray UI candidate, pre-release
  runtime and WebView2 packaging are added to the Phase 0 launcher, and the verification scope is expanded
  and put on hold.
- Combining the GUI with the existing `krasis-lab.exe`: Dismissed because combining the console/GUI
  subsystem and real-time owner in one binary weakens fault isolation.
- Force child shutdown: It is necessary for guard recovery experiments, but it is rejected because it
  intentionally breaks report flush and clean shutdown when used as a normal UI stop.

## Verification gate

- Verify config strict parse, role/path/duration boundary and atomic replace with unit test.
- Verify that the session plan creates three unique output paths and accurate address/credential
  arguments.
- Verify that the stop-file monitor consumes regular signals, converges to the canceled path, and rejects
  the existing/nonregular path.
- Verify that the report bundle contains only the correct two JSON objects and rejects local path·multiple
  JSON·oversize input.
- Windows build and package smoke verify the two executables, lab and launcher, with checksum manifest.
- The launcher core test blocks distribution file tampering and verifies that runtime-owned local data
  does not prevent re-execution.
- Actual GUI click, connect two laptops, safety stop, and clipboard contents are finally confirmed by
  human execution of S-A/S-B to ensure that the automatic test does not suppress live input.
