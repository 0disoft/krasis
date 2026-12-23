## Krasis Wi-Fi Preview g665

### Reconnecting on Windows and Ubuntu

- When the network changes or a paired computer returns, Krasis can retry sooner. A manual disconnect still stops automatic reconnection.
- Krasis remembers successful private addresses by workspace, paired computer and network. A matching address can speed up reconnection when you return to a familiar network. The peer still has to authenticate.
- After two seconds of recovery, the workspace shows retry progress. Use **Retry now** during a wait or **Cancel connection** to stop. Diagnostics shows recent interruptions and their causes.
- After reconnecting, check input, clipboard and file transfer status separately. Resumable transfers slow down when the control connection becomes unstable.

### Updating

Leave both computers idle with Krasis running to receive g665 through the Windows Wi-Fi Preview feed or Ubuntu APT. Approve system input prompts if requested. Existing pairings and layouts are retained.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.

Recovery tests use simulated network changes, loopback connections and separate processes. Real Wi-Fi recovery times can vary.
