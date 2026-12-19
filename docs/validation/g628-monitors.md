# g628 monitor validation

Run the same Go packages with and without the preview build tag. The tests
cover position selection, negative origins, mixed resolutions, logical and
physical endpoint rounding, input retirement, and recovery after a DPI change.

```sh
go test -tags dual_monitor_preview ./internal/control ./internal/wininput ./internal/residentagent ./internal/productlog ./internal/appsettings
KRASIS_SOAK_DURATION=8h go test -count=1 -timeout 9h -v ./internal/peerupdate -run '^TestMonitorSessionSoak$'
KRASIS_SOAK_DURATION=24h go test -count=1 -timeout 25h -v ./internal/peerupdate -run '^TestMonitorSessionSoak$'
```

With the variable unset, the soak test performs a short smoke run. The extended
run keeps two in-process managers alive, closes loopback TLS connections every
30 iterations, checks a synthetic 3840 × 2160 grayscale PNG every 60 iterations,
and records heap, GC and goroutine samples every 300 iterations. Compare multiple
post-GC samples at matching phases. Rising counts warrant investigation. A pass
only demonstrates management exchanges and payload integrity. The fixture uses
a test trust callback and does not exercise physical Wi-Fi, native input, or
the OS clipboard.

## Hardware release gates

Use isolated paired devices with one dual-display host and one single-display
peer. Repeat with Windows and GNOME Wayland as the host. Keep a local input
device available. Record platform, scaling, layout and test duration.

- Check 100%, 125% and 150%, portrait and landscape, both screen orders, and
  negative origins. Use partial bands of 15–85% and 20–90%. Cross both ways at
  each endpoint and midpoint. Verify that the local join never transfers input.
- Disconnect a display, change scale, then reconnect. Require cleanup of prior
  input ownership before a new session. Check Automatic and single-screen mode.
- During 8 h and 24 h sessions, interrupt the test network repeatedly. Collect
  actual input and crossing latency distributions during 4K clipboard traffic.
  Check for stuck keys, duplicate delivery and growing resource use.
- Separately switch input while a file transfer is active in a three-PC
  single-display layout. Verify the final digest. Restart during a staged
  update and verify version, pairing and reconnection on both sides.

Keep the ordinary single-display release gate until physical validation passes.

## g645 regression matrix

Run the workspace host tests alongside the packages above. Exercise both build modes. The mixed-scale cases use synthetic logical bounds for 125% and 150%, physical Windows rectangles at 120 and 144 DPI, and unknown Wayland DPI. They include reversed enumeration, negative origins, horizontal and vertical joins, coordinate round trips, stale selection after unplug and retirement after a scale change. The preview-only Wayland tests also feed a stale ready message after selecting a stacked display.

These cases exercise geometry and lifecycle code. Physical mixed-DPI switching and the extended soak remain separate release gates.
