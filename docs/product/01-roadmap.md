# Roadmap

- Status: Draft
- Owner: cherr

See the [desktop delivery plan](desktop-delivery.md) for proposed minor versions and remaining acceptance work. Existing physical gates below still apply.

## Implementation phases

### Phase 0: Windows Input Safety Verification

Validation plan: `docs/experiments/phase-0-windows-input-feasibility.md`

Current verdict: `IN_PROGRESS`. The v13 wheel path from S-B Precision Touchpad to S-A passed
`601 sent = 601 injected`, capture lifecycle `7/7`, and injection/guard failure `0`. Phase 0 remains open for failure and lifecycle checks, the first test pair, reverse-direction testing,
and the long-duration gate.

- Confirm list of target laptops and peripherals
- Physical input capture and selective suppression verification
- `SendInput`-based injection and synthetic input redelivery prevention verification
- Verify `ReleaseAll` and return to `LOCAL` after abnormal exit, suspend, lock, or network loss
- If the results are unstable, determine the need for a small native input module that maintains Go
  boundaries.

Exit criterion: Reproducibly prevent failures that leave the user without local input, or record them as
implementation blockers.

### Phase 1: Pure state model

Current verdict: `COMPLETE`. Implementation and deterministic testing of executable transition table,
session·lease·epoch·sequence gate, `PressedState`, `ReleaseAll` and `LOCAL` convergence were connected
from `docs/architecture/01-domain-model.md` to 1:1.

- Session, control, epoch, pressed state and 7 state transition table completed.
- Completed testing of duplicate, reverse order, loss/gap, stale identity and reconnection models
- `ReleaseAll` success/partial failure/retry and `LOCAL` convergence verification completed without OS or
  network
- Framed stream reconnection and stale-input integration tests are maintained as secondary grounds for the
  pure model.

Completion of Phase 1 does not replace completion of Phase 0. At user request, GUI implementation for
development and physical device verification are carried out in parallel, but signed limited beta approval
is withheld until evidence of actual device, installation, and recovery is secured.

### Phase 2: Device identity and pairing

- Status: Completed implementation of core, resident API and product CLI/config activation.
- `%LOCALAPPDATA%\Krasis` protected root and durable device identity implementation for each installation
- Existing SAS and signed receipt, 2 minute work deadline implementation
- Implement single-use six-digit PIN PAKE, TLS channel binding, temporary LAN discovery, and GUI pairing.
- Implementation of atomic local trust store of fingerprint·role·capability·revocation
- Identity rotation, alias/permission change and old revoke+replacement atomic mutation implementation
- Phase 0 credential automatic migration is not supported; it is discarded and fixed to a new pairing.

### Phase 3: Transmission and control rights

- Ensures authenticated connections and input sequence
- Acquire, renew, cancel and reconnect control
- ADR 0005 coordinator, caller-injected heartbeat worker and aggregate transmission/reception·gap phase 0
  evidence contract is implemented; Product default is undetermined
- Heartbeat interval and timeout determined through actual pair congestion/power saving experiment
- Fault Injection Test

### Phase 4: Windows Input Integration

- Pure Go and thin Win32 adapter were selected and implemented for the S-A/S-B basic pointer, buttons, and
  Precision Touchpad wheel.
- screen-edge handoff, pointer coordinates, keyboard and mouse transfer
- Physical-device compatibility and long-duration verification

### Phase 5: Resident agent and CLI

- `krasis-agent.exe`, session-local single instance, stale-owner recovery and bounded lifecycle shutdown
  implemented
- Protected bearer credential based loopback local API and
  status/connect/disconnect/pair/diagnostics/safe-stop contract implemented
- agent-owned trust list/revoke and topology projection, strict local API client implemented
- `krasis.exe` status/diagnostics/topology/connect/disconnect/pair/trust/safe-stop, human/JSON output and
  exit taxonomy implemented
- CLI control directory flag > user config > product default > agent runtime precedence implemented
- Implemented separation of HTTP request lifespan and shared supervisor/session runner lifespan
- Single instance, tray lifecycle, local control API
- Status, diagnostic, pairing, disconnect command agreements
- A bidirectional session assembly boundary for a single authenticated connection is implemented.
- listen/dial adapter and fail-safe reconnect supervisor are implemented
- Bounded live-input `krasis-lab agent-session` and local emergency release are implemented
- Separate phase 0 crash guard, parent-kill subprocess recovery and report gate are implemented.
- `SendInput` zero·partial·unknown certainty, repeated press preservation and crash guard protocol v2
  cancel are implemented
- Prepare·commit·conditional rollback and write failure compensation of cursor entry before grant are
  implemented.
- Windows suspend/resume, session lock·disconnect·logoff, lifecycle owner and v7 evidence gate that make
  shutdown and display change terminal cancellation are implemented.
- An evidence gate is implemented to verify input injection failure certainty and cursor rollback results
  in an aggregate-only manner.
- The `phase0-check` evidence gate that combines sequential collection by location has been implemented.
- Heartbeat payload, liveness domain, optional timer worker, explicit live CLI policy and privacy-bounded
  aggregate instrumentation are implemented.
- The v13 input path is not a lab-specific clone, but uses the common core of `agent.RunSupervisor`,
  `agent.RunSession`, and `wininput.SourceHook`; `krasis-lab` has bounded execution and redacted report
- tray UI lifecycle remains in issue #15

### Phase 6: Product Win32 GUI

- Implementation of agent automatic preparation, status and connection management, PIN registration and
  device deregistration
- Implementation of start and end independent of input processing path
- Remaining: Free screen placement/border setting, tray, diagnostic export, accessibility/high
  magnification physical device check (#15)
- Wails/Svelte Rewriting is not a completion condition. Maintain the agent/projection boundary of ADR
  0001.

### Phase 7: Installation and Limited Beta

- Signed installation, firewall instructions, removal and data deletion
- Determining a repeatable regression standard with four real laptops

## Development and release approval boundaries

Implementation of convenience functions for development is not considered completion of Phase 0. The
physical device verification of #4–#7 and the installation/signature conditions of #16 remain open, and
the overlapping E0–E8 classification, default value determination, and evidence matching inspection of #8
are integrated into #20. The four existing verification plans will not be changed to those that have
passed. The safety gate is not completed because the issue has been resolved. Local commit, remote
reflection, CI, and physical device verification are different evidence.
