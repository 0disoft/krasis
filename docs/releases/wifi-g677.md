## Krasis Wi-Fi Preview g677

### Windows pointer movement

- When a Windows mouse move takes at least 50 ms, the installed input worker can position the cursor directly for the next 10 seconds. This aims to reduce repeated stalls while moving across the desktop.
- Pointer speed may feel different during this interval. Drags, held keys, confined cursors and the sign-in desktop retain the previous input path. Krasis never retries a cursor write.
- The change has been tested with simulated stalls. Its effect on physical Windows devices still needs verification.

### Updating

Leave Krasis running on both computers while idle to receive g677 through Windows Wi-Fi Preview or Ubuntu APT. Approve system prompts if requested.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.
