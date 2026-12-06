# ADR 0013: Assign Windows wheel input to the low-level mouse hook

- Status: Accepted
- Owner: cherr
- Scope: vertical/horizontal wheel collection and suppression on Windows `SourceHook`
- Substitute relationship: ADR replaces the Raw Input wheel ownership decision of 0011

## Context

ADR 0011 normalizes relative moves, buttons, and wheels in the `RAWMOUSE` packet to prevent duplication
and order reversal of the same physical mouse. However, actual two-finger scrolling on the 2026-07-15
gram13 Precision Touchpad was observed with the physical wheel 505 circuit in the low-level mouse hook
`capture`, but `sourceInput.wheels=0` in the active agent session of the same build. HP15 destination was
also `destinationInput.wheels=0`, and pointer 1132 and button down/up 2/2 were received normally. The
scroll did not fail in transport or `SendInput`, but did not appear in the Raw Input source.

## Decision

- The relative pointer move and left/right/middle/X1/X2 button are still owned by Raw Input.
- vertical `WM_MOUSEWHEEL` and horizontal `WM_MOUSEHWHEEL` are owned by `WH_MOUSE_LL` callback.
- Normalize the hook's `MSLLHOOKSTRUCT.mouseData` high word to signed 16-bit delta.
- Only when the physical wheel action successfully enters the bounded `SourceSession` queue of the current
  outbound generation, the hook callback returns non-zero to suppress the local wheel.
- Wheels with an inactive session, zero delta, unknown message, Windows injected flag, Krasis tag, or
  self-test tag will not be sent or suppressed remotely.
- Raw Input mapper intentionally ignores the vertical/horizontal wheel flag. Even if a regular mouse
  exposes a wheel to both the hook and Raw Input, the remote wheel is created exactly once in the hook.
- High-frequency mouse move callbacks do not hit wheel mapper and panic boundaries. Only the wheel message
  calls the mapper and does not add blocking I/O or allocation in the callback.

## Results

Precision Touchpad two-finger scrolling and the regular mouse wheel use the same low-level hook path. A
strict global order between Raw Input move·buttons and hook wheels is not guaranteed. Rather than losing
the wheel, this boundary fits the actual Windows input surface, and since the keyboard and mouse already
use different hook/Raw Input sources, ordered transport only preserves the order after entering the queue.

Suppressing the hook event and the sender's actual network write is not atomic. If the sender fails after
the queue offer, the existing source fault cleanup discards the generation and lease. It assumes
successful delivery and does not play the local wheel. The actual transfer of the gram13→HP15 wheel and
the single scroll of a regular mouse are not considered passed until the two devices of the new build are
re-verified.

## Alternatives

- Maintain Raw Input wheel: Dismissed because the actual scrolling of the Precision Touchpad is missing
  505 times.
- Send both the hook and Raw Input wheel, create a time-based dedupe: delay, timer, and device-specific
  heuristic, and reject it because it cannot be proven which event is the original.
- Hook fallback only for Precision Touchpad: Dismissed because the hook event does not have a reliable
  physical device identity and cannot be reliably distinguished from a regular mouse.
