## Krasis Wi-Fi Preview g676

### Sharing input across screens

- The input delay indicator now requires repeated delays in queued input or input application. A brief spike during a screen crossing, high CPU use alone or a late heartbeat no longer triggers the warning. Background traffic still yields immediately under pressure.
- On Windows, the installed input worker requests higher scheduling priority for the thread that applies remote input. This can reduce waiting during heavy workloads. Actual latency depends on the desktop and workload.

### Updating

Leave Krasis running on both computers while idle to receive g676 through Windows Wi-Fi Preview or Ubuntu APT. Approve system prompts if requested.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.
