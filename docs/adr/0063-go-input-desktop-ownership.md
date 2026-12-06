# ADR 0063: Desktop and OS thread ownership in the Go input helper

- Status: Accepted for desktop-ownership primitive; helper transport and installation pending
- Decision date: 2026-09-30
- Related: ADR 0062, ADR 0036, `internal/application/runtime.go`

## Confirmed basis

In the g104 local test of GRAM13/Windows 26100.9457, the child named SYSTEM · System RID 16384 · Elevation
· UIAccess · Console Session 1 opened the Default Desktop with 171 (0xAB) privileges and sent Esc to close
the PIN window. The operational change from g103 is the addition of the DESKTOP_JOURNALPLAYBACK bit 32 to
the request permission. This success is limited to a local Esc path and not a product remote entry
success.

Rather than first turning on new processes and installation paths, Go product implementations separate the
following responsibilities:

1. Freeze the **Desktop Ownership:**-specific goroutine to the Windows OS thread. Opens and connects to
   the default input desktop on the same thread, and double-checks the thread, context, and active desktop
   before every input operation. On shutdown, it restores to the previous desktop and closes only the
   handles it owns.
2. **Perk Helper:** separate service owns desktop workers for verified console users and sessions. Normal
   UI and resident agents maintain normal privileges. Workers will not be started on the product until
   privilege boundaries for install/uninstall/update and local IPC authentication are implemented.
3. **Accept input:** Only input after approval of existing mTLS·peer trust·session/lease/epoch/sequence is
   passed to the helper. It does not allow remote input simply by running as the same user or having a
   desktop handle. We do not create an API that accepts arbitrary PID·command·desktop·execution path.
4. **Recovery:** lease expiration, disconnect, service/worker crash, lock/session change, and key/button
   release during update are transmitted to the same worker. Inputs with uncertain results are not
   re-executed in another backend. Does not bypass existing crash guard and local emergency controls.

## Desktop Ownership Module

`internal/inputdesktop` is an internal module that manages Windows desktop handles and thread lifetimes.
It does not implement services·token elevation·IPC·network·input transmission. `Run` creates a scope with
a dedicated goroutine and `runtime.LockOSThread`, while `Scope.Do` allows operations only on that thread.
Other goroutines, closed scopes, canceled contexts, and non-Default/inactive desktops are rejected before
the operation.

The request mask is verified 0xAB and maintains desktop flag 0, handle inheritance false.
SwitchDesktop·ACL·security policy·journaling hook·process token will not be changed. SID·PIN·Window
text·Clipboard·Key contents are not read or written.

If previous desktop recovery fails, the corresponding OS thread is not returned to the Go pool. The future
helper that received `ErrCleanup` must terminate the process and the supervisor must clean up only its own
processes. Ignores recovery failure and does not continue input in the same helper. The scope callback
must be task bounded/cooperative. Context cancellation does not prove non-transmission of input that has
already started, and `Run` returns after confirming callback termination and cleanup results. The panic
value of callback is not returned, and `Goexit` is also returned as an error after cleanup. The window or
hook created by the callback must be released before the callback returns.

## Current integration status and verification

The desktop ownership module is not currently associated with a product agent. Verifies thread
ownership·cancellation·panic·cleanup failure through inputless inspection of native binding and fake
binding. In the intensive inspection of 2026-09-30 HP15, all 10 tests passed. The actual Windows desktop
opening/connection/recovery test also passed without skipping, and the checkptr test and `go vet` passed.
This check did not send any input and did not test the SYSTEM/UIAccess path. Product versions are not
promoted solely on this internal basis. Automatic updates also do not install new privileged services or
remove PIN protection.

The next step is to implement the bounded/authenticated helper IPC and service installation/removal/update
and then connect the product input adapter. Protective window guards can only be replaced in the exact
session for which the helper has been approved and prepared. Enter A→B PIN, mouse/keyboard/paste in Admin
PowerShell, release pressed input and service failure recovery are then confirmed on both devices.

## See also

- [Go LockOSThread](https://pkg.go.dev/runtime#LockOSThread)
- [SetThreadDesktop](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setthreaddesktop)
- [OpenInputDesktop](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-openinputdesktop)
