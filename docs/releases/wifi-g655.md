## Krasis Wi-Fi Preview g655

### Desktop updates

- Windows launcher startup logs now redact private paths and configuration keys.
- The agent reports whether workspace input is active separately from file transfers. A transfer alone no longer counts as an active input session.

### Workspace development preview

This release includes work on coordinated layout changes, input recovery and resumable file transfers. The standard Windows and Ubuntu packages keep workspace v1 activation **off**. Installing g655 does not migrate existing pairings or require new pairing codes.

Linux and Windows CI now exercise the separate preview build, including mixed-version activation and withdrawal. Physical device migration remains unverified.

### Updating

Leave both apps running and both computers idle to receive g655 through the Windows Wi-Fi Preview feed and Ubuntu APT. Windows may request administrator approval for protected input.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.
