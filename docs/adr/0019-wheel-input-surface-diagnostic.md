# ADR 0019: Measure wheel input surfaces on one device before assigning ownership

- Status: Accepted
- Owner: cherr
- Scope: Phase 0 Windows wheel diagnosis and production ownership review gate
- Substitution Relationship: ADR 0013, 0017 and 0018 replace the unverified evidence conclusion of absence
  of Raw Input wheel

## Context

Gram13's two-finger scroll was applied to the local screen, and the hook·source·destination wheel count of
several `agent-session` reports was 0. However, because the production Raw mapper intentionally ignored
`RI_MOUSE_WHEEL` and `RI_MOUSE_HWHEEL`, 0 is not a value that measures the absence of the Raw Input wheel
flag. The existing ADRs' rejection of the Raw Input candidate based on this value went ahead of the
evidence.

## Decision

- `wheel-surface` simultaneously collects low-level hook and raw input wheel aggregate in one device.
- The contract is
  `krasis-lab wheel-surface --device H-A|H-B|S-A|S-B --duration DURATION --output PATH.json` and the
  schema is `krasis.lab.wheel-surface/v1`. No network, credential, suppression or second laptop.
- The hook separates the synthesized vertical/horizontal wheel without the physical move/button and
  physical/tag. Raw Input counts packet, zero-device, tagged-injected, wheel flag, and signed delta
  total·magnitude.
- Insert the `MOUSEEVENTF_MOVE|MOUSEEVENTF_MOVE_NOCOALESCE` tagged relative move `+1/-1` pair at the start
  and end. A total of four `WM_MOUSEMOVE` are observed and blocked in the hook, and no wheel events are
  created, so raw wheel evidence is not polluted.
- Pass requires at least four sentinel insertions, observations, and blocks, as well as a non-sentinel
  physical move or button down/up. The physical wheel itself is not a gate, and `NEITHER`, which has
  actual interaction, is also valid.
- `observedPath` is `HOOK_AND_RAW`, `HOOK_ONLY`, `RAW_ONLY`, and `NEITHER`. The production wheel owner is
  not confirmed before comparing the gram13 touchpad with the regular mouse.
- The output does not overwrite existing files and does not save coordinates, individual deltas,
  trajectories, or device/window identities.

## Results

Separates wheel ingress from transport and lease. If `RAW_ONLY`, reexamine the hook-owned decision, and if
`NEITHER`, examine the pointer/gesture surface of the Precision Touchpad. `HOOK_ONLY` also leaves a
separate lifecycle problem where callbacks disappear in the active session. `HOOK_AND_RAW` does not
automatically determine owner and dedupe.

Without a hook, sentinel cursor movement may be momentarily displayed on the local desktop. The pair net
sum is 0, but it's not guaranteed to be completely harmless or invisible, so save your important work and
run it on a blank test screen.

## Alternatives

- `agent-session` repetition: Raw wheels that have not been measured are continuously misunderstood as 0,
  so they are rejected.
- Immediate confirmation of hook-owned or raw-owned: Both are rejected due to lack of actual comparison
  report.
- Add `WM_POINTER*` to production immediately: Input surface verification and permission/foreground design
  come first.

## Verification gate

- Collect the gram13 touchpad and regular mouse into new, different outputs.
- Both reports must be completed and pass sentinel health and physical interaction gates.
- Depending on the results, production owner, suppression and dedupe are confirmed as subsequent ADRs.
