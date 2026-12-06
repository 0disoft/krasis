# ADR 0073: Linux X11 user session backend

- Status: Accepted (development build)
- Date: 2026-11-11

## Decision

It reuses the existing authentication, authorization, and session model in Linux and only adds platform
I/O. Windows files do not change behavior other than cross-platforming input error classification
constants. Existing external required function signatures and wire protocols are maintained.

- `internal/x11desktop` covers the local Unix socket, Xauthority, 750ms operation budgets, XKB physical
  key mapping, XTEST injection, the XFIXES cursor, and the X11 grab lifecycle.
- `internal/wininput/*_linux.go`: Implementation of the existing InputAdapter/SourceHook contract. It
  reuses the native owner's screen information to prevent reconnection and re-authentication for each
  moving frame.
- `internal/residentagent/portable_input_linux.go`: A separate crashguard process records the press state
  before injection and releases it independently of the parent EOF.
- `internal/securefs/*_linux.go`: dirfd/openat2/no-follow/no-replace, file life and Close synchronization.
  Namespace changes should only be performed in private directories where there are no untrusted writing
  entities.
- Provides Linux user-specific flock, XDG path, independent process execution, and CLI startup.
- systemd-logind delivers session locking, deactivation, sleep, and termination to existing lifecycle
  events.
- Linux clipboard uses a separate X11 connection and follows the peer approval and clipboard opt-in of the
  existing local API.

## Exclusion and Verification

native Wayland, admin/pre-login input, Linux GUI, file clipboard, and Linux auto-update are not included
in this backend. Even though XWayland exists, it does not report that it supports Wayland. Support for all
Linux distributions or physical Windows↔Linux round-trip performance is not guaranteed based on
Xvfb/cross-compilation results alone.

Go X11 protocol implementation uses the v1 stable version of `github.com/jezek/xgb`. There is no need for
CGO or X11 development headers, and the license follows the module's BSD/patent notice. Version changes
are tracked by Go module summation and verification. Existing Windows dependencies, protocols, and CI
runner do not change.
