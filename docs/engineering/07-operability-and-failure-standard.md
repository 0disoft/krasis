# Operability and Failure Standard

- Status: Draft

## Contract

Operability standard connects code changes to logs, metrics, traces, rollback, runbooks, health checks, incident response, and failure evidence.

## Required Evidence

- Phase 0 source of truth: `docs/ops/ci.md`, `docs/experiments/device-probe-runbook.md`,
  `docs/desktop/local-data.md`, `docs/adr/0004-phase-0-crash-guard.md`,
  `docs/adr/0007-windows-agent-lifecycle-owner.md`,
  `docs/adr/0031-peer-dispatch-and-input-queue-evidence.md`
- Owner: UNASSIGNED
- Merge-blocking validation: VALIDATION.md
- Related checklist: CHECKLIST.md

## Phase 0 Failure Evidence

- Do not start live-input commands without a bounded duration and explicit user confirmation.
- Record supervisor, liveness, source queue, destination disposition, control-flow, and crash guard results as aggregate JSON that cannot reconstruct a person's input. Do not overwrite existing reports.
- Failure reports are evidence. Neither the launcher nor the CLI deletes them automatically. See [Desktop local data](../desktop/local-data.md) for retention and deletion rules.
- A connection, hook, lifecycle monitor, or guard failure requires stopping suppression, running `ReleaseAll`, closing the connection, and returning to `LOCAL` or the terminal `FAULT` state. Do not continue sharing input.
- Hosted CI exercises deterministic ports and Windows API mocks. It does not reproduce a physical mouse, a Precision Touchpad, foreground behavior, Modern Standby, or public Wi-Fi. Record physical device evidence separately in [experiment results](../experiments/results/).

## Phase 0 Operational Boundary

Phase 0 did not include a production background service, a metrics or tracing backend, a dashboard, alerts, installer rollback, or automatic report uploads. The `.cache`, `build`, `dist`, `reports`, and `secrets` directories are neither a health signal nor a source of truth. Do not clean them in bulk without distinguishing disposable files from evidence that must be kept.

## Review Blockers

- A change bypasses the source of truth.
- A change weakens validation or hides skipped checks.
- A change lacks failure, recovery, security, performance, or test evidence where relevant.
- A cleanup path can erase the current failure evidence or an in-use credential pair without explicit user intent.
- A hosted-CI pass is presented as proof of physical Windows input behavior.
