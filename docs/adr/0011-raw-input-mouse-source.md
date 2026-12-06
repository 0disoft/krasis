# ADR 0011: Use Raw Input packets for the Windows mouse source

- Status: Accepted
- Owner: cherr
- Scope: Capturing mouse input and local suppression on Windows `SourceHook`
- Subsequent decision: vertical/horizontal wheel ownership is replaced by ADR 0013

## Context

The existing source mapper used the screen coordinate difference between `WH_MOUSE_LL` and
`MSLLHOOKSTRUCT.pt` as the relative movement amount. At the border of the screen, the cursor coordinates
were fixed or the directions were mixed, so that the physical device continued to move outward, but a
small movement, movement in the opposite direction, or zero delta was transmitted to the remote.

In the right border shadow of 2026-07-15 S-A/HP15, Raw Input observed 884 packets in the outer edge
direction, but the hook coordinates were classified as 368 packets in the outer direction, 384 packets in
the inner direction, and 178 packets with no change in X. At the left border of the S-B/gram13 Precision
Touchpad, there were 625 raw inputs in the outer direction and 0 in the inner direction, but the hook
coordinates were 251 in the outer direction, 278 in the inner direction, and 96 with no change in X. Since
all of S-B's 675 Raw Input packets were zero device handles, `hDevice == 0` cannot be treated as a defect
or synthetic input.

## Decision

- The relative movement of Windows mouse, left/right/middle/X1/X2 button and vertical/horizontal wheel are
  normalized from one Raw Input `RAWMOUSE` packet.
- The order of actions within one packet is move, left/right/middle/X1/X2 down/up, vertical wheel,
  horizontal wheel. Mouse actions are not duplicated in both hook and raw input paths.
- `WH_MOUSE_LL` is used only to observe the latest screen X coordinates, determine Windows injected flag
  and Krasis tag, and suppress local mouse events of active outbound lease. The hook screen coordinate
  difference is not used as a remote pointer delta.
- The keyboard maintains the existing `WH_KEYBOARD_LL` scan-code path.
- The source-only fixed OS thread owns the message-only window, Raw Input mouse registration, and two
  low-level hooks. It shares the process-global hook gate with other Krasis components that register mouse
  TLC in the process.
- The current `WM_INPUT` taken out by `GetMessage` is read as `GetRawInputData`, and all packets
  accumulated in the meantime are drained into the `GetRawInputBuffer` loop of the 8-byte aligned 64KiB
  reuse buffer.
- It does not create goroutines or dynamic slice and buffer allocation per packet. Each normalized action
  offers non-blocking to the existing bounded `SourceSession` queue in packet order.
- `hDevice == 0` of relative packet accepts normal input including Precision Touchpad. known
  Krasis/self-test extra-info is not retransmitted.
- Absolute mouse movement is not transmitted from the Phase 0 source. Support buttons and wheels of the
  same packet continue to be processed.
- If Raw Input registration/read/parse, hook installation, or message loop fails, the component fails and
  converges to session cleanup. Queue overflow also immediately discards the active generation as before.

## Results

Remote relative movement does not depend on absolute coordinate clipping of screen borders and Windows
pointer acceleration. The move·button·wheel sequence of the same mouse packet is also owned by one source.
In a 1000Hz device, input accumulated after the current packet is drained in batches, and the buffer is
reused during the session.

Receiving Raw Input packets and suppressing low-level hooks are not part of an atomic Windows API. If a
Raw Input read or queue fails immediately after suppressing a physical mouse hook event in an active
lease, that one event may disappear both locally and remotely. In this case, suppression is lifted by
discarding source generation and lease without guessing or replaying the delivery. We do not assume that
this gap can be eliminated in the long term without a driver.

The global inter-device ordering between raw input and keyboard hook does not create a separate timestamp
correlation. Only the internal order of the same mouse packet is preserved. Absolute pointing device,
swapped physical buttons, queue margin for 1000Hz continuous load, and actual end-to-end latency are not
considered as product passing until revalidation of the destination device.

## Alternatives

- Maintain hook screen coordinate delta: Reject because direction reversal and edge loss are reproduced in
  two real devices.
- Only the pointer is Raw Input, the button·wheel is maintained as a hook: the move and click order of the
  same mouse can be reversed between the two channels, so it is rejected.
- Switching to Raw Input Keyboard as well: Since the current pointer defect has been exceeded and the
  keyboard hook operates without delay in the actual device, a separate decision will be made when a
  subsequent need arises.
- kernel driver: Phase 0 It is dismissed because it exceeds the scope of user-session and the necessity is
  not proven by the current evidence.
