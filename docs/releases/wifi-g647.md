## Krasis Wi-Fi Preview g647

### Recovering from a delayed input handoff

- **Windows:** Protected input now gives the input and release workers a shared startup deadline. This leaves time to retire a stalled worker and report the outcome before the service stops waiting. Diagnostics distinguish a timeout, a closed connection and a truncated readiness message.
- **Ubuntu on Wayland:** If the other computer takes too long to accept control, Krasis asks the capture helper to pause before its watchdog exits. Once cleanup is confirmed, Krasis can reconnect using the saved pairing. A late response cannot take control of the expired handoff.
- **Automatic recovery:** A new explicit local connection on Linux clears a previous recovery pause once the destination has been saved. Automatic and remote requests do not clear that pause.

If Krasis cannot confirm that input was released, it still stops and asks for recovery. A connected session alone does not establish that Windows protected input is active.

### Updating

Leave the apps running and let both computers go idle to receive g647 through the Windows preview feed and Ubuntu APT channel. Existing pairings are preserved. Windows may prompt for administrator approval to refresh protected input.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.
