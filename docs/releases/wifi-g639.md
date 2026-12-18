## Krasis Wi-Fi Preview g639

### Ubuntu update continuity

This maintenance preview provides the first upgrade path from g638 with the same Wayland capture helper. It bumps the agent generation without changing input behavior or pairing data.

When updating from g638, Krasis can keep an approved capture session paused for up to 20 seconds while the agent restarts. Automatic reconnection can reuse it for the same paired computer with one display, one active switching edge and the same capture layout.

If the portal session ends, the time limit expires or a permission is revoked, Ubuntu may ask for approval again. Remote input and clipboard permissions are separate. Upgrades from g637 or earlier may also require a new approval.

### Updating

Windows and Ubuntu receive this preview through their automatic update channels. Leave both apps running and allow the computers to become idle. Existing pairings and signing keys are preserved.

For manual installation, verify your download against `SHA256SUMS.txt`. Extract `krasis-wifi-windows-x64.zip` into a new folder on Windows x64 or install `krasis-workspace-g639_amd64.deb` on Ubuntu amd64.
