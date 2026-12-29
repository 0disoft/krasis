## Krasis Wi-Fi Preview g695 · 0.16.0

- Windows can reconnect to the saved peer before the management window
  opens after a verified update, even when preloading was unavailable.
- On Ubuntu Wayland, a delayed input permission grant can restore capture
  without dropping an established connection.
- Diagnostics compare input permissions and recovery times on both PCs.
  A failed status refresh no longer loses track of an active collection.
- Large clipboard shelves use less memory during saves. Folder filters and
  edits made while saving are preserved, and recent items resume refreshing
  after a read failure.
- Device settings offer separate retries for pointer speed and switching
  mode. Canceling file selection keeps the transfer history visible.

Ubuntu users on g678 or earlier should install the official 0.9.4 g679
bridge first. Users on g679 or later can update directly to g695.
