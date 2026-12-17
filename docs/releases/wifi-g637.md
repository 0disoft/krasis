## Krasis Wi-Fi Preview g637

### Fewer conflicting status checks

Krasis now checks each connected peer's status once every two seconds and shares the result between app controls and update transfers. Previously, both could check at the same time, causing the peer to reject one request with HTTP 429 and delaying the next operation.

### Independent transfers

Update bundles, diagnostics and device files can continue transferring while another transfer waits for a response. The existing server concurrency limits remain in place.

In a local TLS test with a 20 ms status delay, each of three 10.5-second runs completed five status checks and five bundle checks without an HTTP 429 response.

### Updating

Existing pairings and signing keys are preserved. Windows and Ubuntu receive this preview through their automatic update channels. To check manually, open **Device Updates**.

For manual installation, verify your download against `SHA256SUMS.txt`. Extract `krasis-wifi-windows-x64.zip` into a new folder on Windows x64 or install `krasis-workspace-g637_amd64.deb` on Ubuntu amd64.
