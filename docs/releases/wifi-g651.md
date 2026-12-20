## Krasis Wi-Fi Preview g651

### Keep Wayland input capture during a planned restart

A running g651 Ubuntu agent can now keep its approved input capture session paused during a clean maintenance restart of the same version. Previously this handoff required a package replacement.

- When the same trusted computer reconnects automatically within 20 seconds, Krasis can reuse the existing capture helper without another input capture prompt.
- This requires one display, one active edge, the same capture layout and an unchanged helper. No Ubuntu settings change is needed.
- The handoff does not apply to manual disconnection, screen lock, crashes or forced termination. Ubuntu may request approval if the portal session ends. Remote input and clipboard permissions remain separate.

### Updating

Leave both apps running and both computers idle to receive g651 through the Windows preview feed and Ubuntu APT channel. Existing pairings are preserved. Windows may ask for administrator approval for protected input.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.
