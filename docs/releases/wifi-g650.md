## Krasis Wi-Fi Preview g650

### Reconnect when only one computer is retrying

If one computer shows **Reconnecting** while its paired computer is waiting for a connection, the waiting agent can now rejoin the session automatically. This helps after an agent restarts while the other computer is still trying to reconnect.

- Krasis waits for repeated signals at least five seconds apart over the authenticated management connection.
- The waiting computer checks the saved device identity and input permissions before connecting. It leaves other active sessions alone.
- A manual disconnect, paused recovery or expired permission prompt prevents automatic rejoining. If a computer is offline, the two agents must first regain contact.

### Updating

Update both computers to g650 for recovery in either direction. Leave both apps running and the computers idle for the Windows preview feed and Ubuntu APT updates. Existing pairings are preserved. Windows may request administrator approval for protected input.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.
