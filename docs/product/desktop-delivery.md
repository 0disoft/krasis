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
