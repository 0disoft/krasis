# Documentation

- Status: Draft

## Start here

- [Install and use Krasis](../README.md)
- [Ubuntu Wayland and Linux X11](linux.md)
- [Command-line interface](cli/README.md)
- [Architecture overview](../ARCHITECTURE.md)
- [Windows and Ubuntu updates](desktop/updates-guide.md)

The guides below include the current engineering references as well as historical architecture decisions and test records. Historical records describe the builds and test environments named in each document.

## Source of Truth

- Product scope source: docs/product/02-spec.md
- Architecture decisions source: docs/adr/*.md
- Operational standard source: docs/ops/00-operational-contract.md
- Network exposure and listener recovery: docs/ops/network-exposure.md
- Validation source: VALIDATION.md
- Agent routing source: .agents/context-map.md
- Agent management revocation contract: docs/agent/management-contract.md
- Repository hygiene source: .editorconfig, .gitattributes, .gitignore
- Desktop installer source: docs/desktop/installers.md
- Desktop auto-update source: docs/desktop/auto-update.md
- LAN address recovery: docs/desktop/address-recovery.md
- Desktop local data source: docs/desktop/local-data.md
- Phase 0 desktop launcher source: docs/desktop/phase-0-launcher.md
- Desktop OS support source: docs/desktop/os-support.md
- CLI command contract source: docs/cli/command-contract.md
- CLI config source: docs/cli/configuration.md
- CLI output and exit-code source: docs/cli/output-and-exit-codes.md
- Phase 0 Windows input feasibility plan: docs/experiments/phase-0-windows-input-feasibility.md
- Phase 0 device probe runbook: docs/experiments/device-probe-runbook.md
- Phase 0 redacted hardware result: docs/experiments/results/2026-07-16-study-pair-v13.md
- Pre-auth admission and trusted-private listener decision: docs/adr/0033-hybrid-pre-auth-admission.md
- Exact active-lease management revocation decision: docs/adr/0034-exact-active-lease-management-revocation.md
- Product identity and mutual pairing decision: docs/adr/0035-product-identity-and-mutual-pairing.md
- Product pairing user flow: docs/product/04-pairing-user-flow.md
- Resident agent ownership decision: docs/adr/0036-resident-agent-and-local-api-ownership.md
- Resident agent local API: docs/agent/local-api.md
- Resident agent operations: docs/ops/resident-agent.md
- Local secure-write inventory: docs/security/local-write-inventory.md
- Phase 0 foreground fallback decision: docs/adr/0028-bounded-foreground-thread-attach-fallback.md
- Phase 0 focus restore fallback decision: docs/adr/0029-bounded-focus-restore-thread-attach-fallback.md
- Phase 0 degraded focus release decision: docs/adr/0030-degraded-focus-restore-does-not-terminate-session.md
- Phase 0 v19 focus restore hardware result: docs/experiments/results/2026-07-18-study-pair-v19.md
