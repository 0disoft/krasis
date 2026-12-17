## Krasis Wi-Fi Preview g638

### Fewer Wayland permission prompts during Ubuntu updates

Starting with an agent already running g638, Krasis can pause an approved Wayland input capture session for up to 20 seconds while replacing the agent. When the new agent automatically reconnects to the same paired computer, it can resume capture without waiting for another prompt.

This works with one display, one active switching edge, the same capture layout and an unchanged capture helper. If the session expires, permission is revoked or the helper changes, Ubuntu may ask again. Remote input and clipboard permissions remain separate.

**Upgrading from g637 or earlier may still require approval once.** The outgoing agent needs g638 or later to keep the session open.

### Updating

Windows and Ubuntu receive this preview through their automatic update channels. Existing pairings and signing keys are preserved. No Ubuntu settings changes are required. To check manually, open **Device Updates**.

For manual installation, verify your download against `SHA256SUMS.txt`. Extract `krasis-wifi-windows-x64.zip` into a new folder on Windows x64 or install `krasis-workspace-g638_amd64.deb` on Ubuntu amd64.
