# ADR 0018: Use separate OS threads for low-level hooks and Raw Input

- Status: Accepted
- Owner: cherr
- Scope: Windows source input thread, message loop and boundary observation serialization
- Subsequent relationship: complements the hook-owned wheel lifecycle of ADR 0013 and ADR 0017

## Context

In the 2026-07-15 gram13→HP15 v11 experiment, Raw Input pointer 628 times and button down/up each 14 times
were transmitted from the source, and the destination was injected pointer 627 times and button down/up
each 14 times. On the other hand, gram13's `hookObserved`, `synthesizedObserved`, `mapped`, queue and
`sent` were all 0, and two-finger scroll was applied to the gram13 local window. HP15's
`destinationInput.wheels` was also 0.

Both hook observation numbers before classification are 0, but since the target window is scrolled, wheel
flag classification or transport is not the cause. The existing `SourceHook` installed `WH_KEYBOARD_LL`,
`WH_MOUSE_LL` and a message-only Raw Input window into one OS thread, and repeated `GetRawInputBuffer`
after each `WM_INPUT` until the queue was empty. The Windows low-level hook sends a message to the
installation thread and calls a callback, and when it times out, it can be removed without notice in
Windows 7 or later. If you place continuous Raw Input drain and hook dispatch in the same message loop,
you can create a partial failure in which only the hook disappears while Raw Input continues to operate.

## Decision

- `WH_KEYBOARD_LL` and `WH_MOUSE_LL` are owned by a fixed OS thread and message loop dedicated to
  low-level hooks.
- Raw input registration, message-only window, current packet read and buffered drain are owned by a
  separate fixed OS thread.
- The entire ready callback of `SourceHook` is called only after both threads process the ready message.
- If any thread terminates abnormally, the common child context is canceled and another thread is
  reclaimed. Distinguish between parent context cancellation and component failure, and preserve the
  `low-level-hook` or `raw-mouse` boundary for failure.
- Child counts share a cleanup deadline of 2 seconds. If it is not completed within the deadline, it
  terminates with `thread-join` failure, but ownership of the process-local hook session is not released,
  preventing retry of the same process from installing the second set of hooks.
- The message loop in the hook·Raw Input·wheel window waits for a cancellation event and a message
  together. `WM_QUIT` Cancellation is checked between messages without posting or waiting for the queue to
  be empty. Unprocessed messages already confirmed using `MWMO_INPUTAVAILABLE` of
  `MsgWaitForMultipleObjectsEx` are also kept as wake-up targets. Event signal failures have a native wait
  fallback of up to 250ms. The event is closed after joining the signal goroutine, and the actual native
  owner recovery rule remains the same.
- When the cleanup timer and completion notification are prepared together, notifications with completion
  times before deadline are retrieved first. Actual delays and non-collections are left as failures and
  classified as `thread-join-low-level-hook`, `thread-join-raw-mouse`, `thread-join-wheel-capture`, and
  `thread-join-multiple`.
- The latest pointer X, updated by the hook thread and read by the raw input thread, is shared as atomic
  state.
- To prevent two threads from calling a single stateful boundary detector at the same time, we serialize
  the entire boundary observer into a short mutex. The detector and bounded queue offer do not continue to
  perform blocking I/O.
- The Raw Input buffered drain itself is maintained for high-frequency packet processing. This drain can
  no longer prevent the hook thread from dispatching messages.

## Results

Even with a 1000Hz Raw Input backlog, the low-level hook message loop is dispatched independently.
Keyboard and wheel suppression eliminates the structural path to Windows timeout due to Raw Input
move·button processing. The global order in which pointer·keyboard·wheel actions enter the boundary
detector is the mutex acquisition order and does not guarantee the absolute temporal order of the physical
device. As before, ordered transport only guarantees the order after entering the source queue.

Failure to post a Windows wake message or stopping child cleanup does not cause the parent to join
indefinitely. However, since the OS thread is not forcibly terminated, a process restart is required for
normal rearrangement after cleanup deadline failure.

Since Windows does not directly notify the removed low-level hook, you must re-verify whether
`hookObserved`, `synthesizedObserved`, `sent`, HP15 `destinationInput.wheels` in the actual gram13
increases and the local gram13 scroll stops.

The Win32 behavior of cancel events and message waiting follows
[MsgWaitForMultipleObjectsEx official documentation](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-msgwaitformultipleobjectsex).

## Alternatives

- `GetRawInputBuffer` Limits only the number of repetitions: It only lowers the possibility of starvation
  and is rejected as it leaves a combination of the lifecycle of a hook and a high-frequency source.
- Periodically reinstall the hook: It is unknown whether it has been removed, and it is dismissed because
  it creates duplication of normal callbacks and input loss sections.
- Reintegration with Raw Input wheel: Dismissed due to existing evidence that gram13 Precision Touchpad
  does not provide a Raw Input wheel.
