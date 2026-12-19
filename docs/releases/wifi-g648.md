## Krasis Wi-Fi Preview g648

### Automatic repair for stopped Windows protected input

- The Windows workspace checks for a stopped protected input service even while minimized to the tray. Once it confirms the stop, it starts the existing repair process without requiring a click on **Repair**.
- Windows may still ask for administrator approval. If you cancel or repair fails, use **Repair** to try again. Krasis does not repeat the prompt automatically in the same workspace session.
- After repair, Krasis attempts to resume the previous connection only if the saved peer is still trusted and you have not disconnected. A previously disconnected workspace does not choose a device for you.

### Updating

Leave both apps running and let the computers go idle to receive g648 through the Windows preview feed and Ubuntu APT channel. Existing pairings are preserved. The new service repair behavior applies on Windows once g648 is running.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.
