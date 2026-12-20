## Krasis Wi-Fi Preview g653

### Windows version reporting in the system tray

Previously, a paired computer could lose sight of the Windows app version when a hidden window stopped refreshing, even though the agent was still connected.

- The Windows desktop app now reports its cached version and update state to the local agent every five seconds, independently of the window.
- Background reports and visible refreshes share a single reporting path to avoid overlapping requests. These reports do not check the release feed or start an installation.
- Stale reports still expire when the app stops. The paired device continues to require a recent observation before displaying the version.

### Updating

Leave both apps running and both computers idle to receive g653 through the Windows Wi-Fi Preview feed and Ubuntu APT. Existing pairings are preserved. Windows may request administrator approval for protected input.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.
