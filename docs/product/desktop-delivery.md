# Desktop delivery plan after g634

These are proposed review milestones. The branch retains the current version and preview gates.
Each row describes work present in the branch and what still needs evidence or implementation
before that milestone can ship. Effort is relative and includes verification.

| Milestone and priority | Dependency, effort, risk | Code in this branch and intended benefit | Remaining acceptance work |
| --- | --- | --- | --- |
| 0.10 P0 | g634, medium, medium | Isolate launch receipts in frontend/src/app-open-bridge.test.js. Centralize file dependencies in internal/peerupdate/file_large.go and network composition in internal/residentagent/product_runner.go. TestReadmeTransferLimitsFollowCapabilities checks documented transfer limits to reduce divergent behavior. | Run installed mixed-generation pairs in both directions. Extend capability coverage beyond files and clipboard. |
| 0.11 P0 | 0.10, medium, high | internal/residentagent/listener_adapter.go stores the adapter earlier. frontend/src/NetworkRecovery.svelte offers explicit recovery when binding fails. The connector distinguishes an unavailable search from no match. TestHundredSameAdapterAddressMigrations exercises injected address changes without a real network. | Follow [address recovery](../desktop/address-recovery.md) on a physical pair. Test a real address change, cold boot, blocked discovery, multiple adapters and manual stop. Never broaden the bind on failure. |
| 0.12 P1 | 0.11, medium, medium | frontend/src/workspace-poll.js keeps a slow read from blocking other views. NativeApp.svelte refreshes on focus and network return to limit stale status. | Compare idle CPU and IPC counts with g634. Test wake and focus under load. Evaluate replacing remaining polls with state notifications. |
| 0.13 P0 | 0.10 and 0.11, high, high | internal/residentagent/runtime_diagnostics.go reports stage histograms and p95/p99 bucket ceilings. The pair values in microseconds use zero for no observations and -1 above 100 ms. These are per-interval stage limits, not end-to-end timings. internal/control/lease_cycle_test.go checks return to local ownership over 10,000 cycles including failed release. | Compare end-to-end p95 and p99 during transfers. Run physical handoffs and a 24-hour soak with lock, sleep and disconnect. Require zero stuck keys and buttons. |
| 0.14 P1 | 0.10 and 0.12, medium, high | internal/peerupdate/clipboard.go supports session text, saved text and saved text with images for the selected peer. internal/localapi/clipboard_access.go isolates the new field on v3. NativeApp.svelte provides a focused shelf shortcut. | Check restart, revocation and repeated copies on both operating systems. Multiple stored peer policies and an OS-wide shortcut remain separate work. |
| 0.15 P1 | 0.10 and 0.13, high, high | internal/peerupdate/filetransfer/progress.go gates faster pacing on verified progress. frontend/src/VerifiedRate.svelte reports confirmed bytes per second, estimated time left and the resume window. filetransfer/queue.go handles pending item edit decisions. | Compare identical files on the same Wi-Fi link with g634. Target twice the verified rate with no input regression. Exercise stall, resume, cancellation, reverse traffic and old peers. Finish retry UX and isolate remaining queue logic. |
| 0.16 P1 | 0.12 and 0.13, high, high | internal/workspacehost/monitor_tiles.go and frontend/src/MonitorBoundary.svelte show selectable outer edges and refresh the map while the settings window has focus. The existing preview gate stays in place. | Verify dual-to-single physical crossings in both directions with mixed scaling, hot unplug and internal seams before promotion. Dual-to-dual remains out of scope for the current build. |
| 0.17 P2 | 0.11 through 0.16, high, high | frontend/src/SwitchBoard.svelte shows manual routes and target roles. DeviceDirectory.svelte surfaces workspace suggestions for explicit selection. | Exercise three and four physical PCs with stale peers and simultaneous requests. internal/residentagent/three_devices.go now routes up to three distinct peer edges on a single-display Windows host. Confirm physical simultaneous pushes and blocked admission on stale targets. Preserve one input owner. |

## Compatibility and rollback checks

- Test the desktop with the previous agent and the previous desktop with the new agent.
  A missing clipboard v3 endpoint falls back to older status reads. New actions require a capable agent.
- Check CONFIRM_NETWORK only during a matching listener bind failure. Reject stale identity,
  manual stop and ambiguous matches. An address is committed only after a successful bind.
- Require explicit disable before changing an active scope. ENABLE_TEXT_SESSION leaves no
  persistent grant. ENABLE_TEXT and ENABLE_IMAGES bind the restricted consent to one peer.
  Older readers that require matching file and media markers must never broaden a grant.
- Check the v2 layout endpoint with a previous agent. Only requests without a third target
  can fall back to v1. Clear a four-PC preview layout before downgrading.
- STATUS_BATCH_PROGRESS readers opt into resumeSeconds with X-Krasis-Resume-Window.
  Existing readers continue receiving the original job format.
- Check that absence of X-Krasis-Verified-Pacing retains previous transfer timing.
- Reverting the branch should require no database migration. Use the existing signed distribution
  process for any installed-version changes. Record OS, build, test conditions and aggregate
  findings without clipboard data or private network identifiers.

## Follow-up review

The following changes are under review on top of the migration preview.
Milestone numbers are planning labels. Shipping versions and gates are unchanged.

| Target | Implemented here | Remaining evidence or work |
| --- | --- | --- |
| 0.10 | Intersect file features with generation, split CLI parsing and output, extract network composition, check APT version agreement | Installed mixed-generation pairs, update and downgrade trials |
| 0.11 | Optional OS-resolved .local candidate, peer-specific preferences and endpoint deduplication | DHCP, blocked broadcast and multi-adapter trials on physical PCs |
| 0.12 | Windows projection invalidations, fallback polling and workspace defaults guidance | Linux notifications, measured idle IPC and UI latency |
| 0.13 | Reader-owned decoded frame and queue barrier regression checks | End-to-end timing and 24-hour sleep, lock and failure testing |
| 0.14 | Separate consent persistence, previous scope reminder, text filter | Cross-OS revocation tests, global shortcut and timed items |
| 0.15 | Prioritize a pending file and back off after a verified offset regression | Wireless throughput and concurrent input measurements |
| 0.16 | Reject geometry changes between desktop review and selection | Physical mixed-DPI and unplug checks before lifting preview gates |
| 0.17 | Indexed peer lookup and table-driven edge conflict checks behind existing limits | Four physical PCs and simultaneous requests |
| 0.18 | Explicit profile backup, review and digest-checked restore | Real device rollback drills and v1 release gates in [transition plan](v1-transition.md) |

## Review milestones 0.19 through 0.26

These are planning labels on the consolidated draft branch. No shipping version, generation, signature, update channel or production preview gate changes here.

| Target | Review scope | Remaining work before promotion |
| --- | --- | --- |
| 0.19 | `internal/peerupdate/feature_report.go` provides a shared file capability report to `krasis-cli --json update features ALIAS` and the device panel. Only `INSPECT_FEATURES` adds the report to the local update reply. Unknown or stale support never authorizes a transfer. | Rehearse signed mixed-version updates and downgrades. |
| 0.20 | `internal/residentagent/product_dial.go` overlaps name lookup and discovery after a saved address failure. `frontend/src/RecoveryName.svelte` supports explicit name invitations. | Measure DHCP recovery p95 on real networks including blocked multicast, suspend and multiple interfaces. The saved dial still precedes discovery. |
| 0.21 | `internal/launcher/watch_linux.go` reuses packaged watcher observations. Tray disconnect, desktop readiness and observed state changes invalidate the UI. `frontend/src/workspace-services.js` isolates file, monitor, profile, recovery, diagnostics and clipboard calls. | Verify IPC and latency on installed builds. Linux still polls for changes outside the watcher. |
| 0.22 | `internal/control/boundary.go` supports two pushes with retreat within 650 ms or outward samples over 180 ms. Windows portable and worker sessions support both gestures. The Linux portal supports double push only. Shortcut-only mode blocks automatic changes to another paired route while retaining the current pair and emergency return. Existing return and release paths remain unchanged. | Verify physical handoffs, continuous motion, lock, suspend and a 24-hour soak. `internal/peer/pointer_scale.go` scales relative moves per peer from 50% to 200% and clears fractional movement on lease changes. Measure physical end-to-end latency separately from agent timing. |
| 0.23 | `internal/residentagent/clipboard.go` checks per-peer ceilings for new sync grants. `internal/clipboardshelf` and `ClipboardShelf.svelte` add capacity, in-view recent copy order, duplicate review and batch deletion excluding favorites. Optional Ctrl+Shift+Y uses the desktop shortcut registry. | Test OS conflicts, portal approval and revocation. Optional temporary items are cleaned on the next shelf listing after 24 hours. Starring an item cancels its timer. This is housekeeping, with no guarantee of secure erasure or a hard access deadline. Older builds ignore the expiry sidecar. Explicit shelf offers retain their own consent flow. |
| 0.24 | `internal/peerupdate/file_queue.go` coalesces queue wakes after persistence, maintenance, peer recovery or batch decisions. `QUEUE_RETRY` requires a new native selection and fresh identity. Only a failed or expired regular entry may be replaced. The same name and known size are required. A new selection may contain different bytes. `file_pacing.go` withdraws boost on slow verified progress. | Validate the unit-tested provisional 256 KiB/s threshold and verify large batches, interruption and input latency on Wi-Fi. |
| 0.25 | `internal/residentagent/three_devices.go` uses variable route lists and rejects duplicate identities and edges. `internal/control/monitor_boundary.go` checks connected rectangles, collisions and unique exterior edges. | Capture remains gated at two monitors. ThreeDeviceLayout.svelte previews drag changes and checks occupancy again before apply. Verify mixed DPI, unplug and four physical PCs. |
| 0.26 | `internal/appsettings/workspace_backup.go` retains the current and up to four earlier local snapshots. `ProfileBackup.svelte` shows differences before checked restore. workspace-profiles.js remembers explicit choices by display context for tied candidates and suppresses dismissed recommendations for 24 hours. DiagnosticOverview.svelte combines device and agent status. | Injected disk-full failures preserve history during staging. Verify native filesystem behavior on power loss and failed replacements. |

### Name invitations and policy rollback

On the listening PC, open the paired device details and explicitly offer this PC’s name for two minutes. On the connecting PC, fetch it during that window, review the name and save it. This requires a working authenticated management channel. The optional `recoveryName` feature is scoped to one fingerprint at a time. Only a lowercase single-label .local name is accepted. A suggestion grants no connection or pairing. Older agents can ignore it. If name service is unavailable, existing LAN discovery remains available.

`LIMIT_TEXT`, `LIMIT_IMAGES` (text and images) and `LIMIT_ALL` change the local ceiling only when sync is off. They do not enable sync. Older agents do not enforce these ceilings. Disable sharing before downgrading and review consent again before enabling it. Clear recovery hints and turn off optional shortcuts in the UI if desired. The original workspace backup remains readable by prior builds. Archive history and local preferences are separate protected files. Restoring a profile never restores identity, address, clipboard grants or input ownership. No database migration is required.


### Verification scope for the consolidated branch

Authenticated GET `/v1/handoff-timings` returns count and nearest-rank p50, p95 and p99 in microseconds for the last 128 valid completed source exchanges across all peers, from request write to grant read. Restarting the agent clears the window. No peer or input details are recorded in this window. A missing endpoint or empty sample displays unknown.

One Linux run of the 10,000-event framed in-memory delivery test measured p50 4.799 µs, p95 10.279 µs and p99 18.214 µs. This separate test uses simulated input. Local file chunk benchmarks measured approximately 1718 MB/s serving, 284 MB/s receiving and 1664 MB/s uploading. Neither benchmark predicts Wi-Fi performance.

Disable shortcut-only switching before a downgrade, since older builds may resume automatic route changes. The Vite 8.4.4 lockfile update is isolated in merge 7953b4c. Reverting that merge against its first parent restores the previous dependency graph. Reinstall from the restored lockfile and rerun both native builds before packaging.
