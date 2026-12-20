## Krasis Wi-Fi Preview g652

### Windows recovery after an update

- If a newer agent is running while the Start menu still points to an older workspace, the g652 launcher checks the staged app against the agent's generation and exact build. If verification fails, it leaves the older app closed.
- The new Windows agent gives the incoming app 30 seconds to register. If the older registration remains unchanged and automatic recovery is enabled, the agent requests one launch of the matching verified app.
- The app uses the saved pairing to resume the connection. A manual stop or a change to the recovery session cancels the pending recovery.

### Updating

Leave both apps running and both computers idle to receive g652 through the Windows Wi-Fi Preview feed and Ubuntu APT. Windows may request administrator approval for protected input. The Start menu check takes effect once the g652 launcher is registered.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.
