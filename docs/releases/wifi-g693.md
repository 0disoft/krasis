## Krasis Wi-Fi Preview g693 · 0.16.0

- When the Windows launcher preloads this update, the replacement app
  hashes the installer while input is still connected. It reuses that
  result only for the same locked file and still checks the manifest,
  executable identity and expected build before requesting approval.
- The Windows installer reuses the diagnostics directory for each
  checkpoint, rechecking its permissions before writing each receipt.
- Additional timing events distinguish agent availability and installer
  verification from the administrator approval prompt.

Ubuntu users on g678 or earlier should install the official 0.9.4 g679
bridge first. Users on g679 or later can update directly to g693.
