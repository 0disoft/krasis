## Krasis Wi-Fi Preview g689 · 0.16.0

- Windows now keeps verified startup files locked during agent replacement
  so it can reuse the verified agent digest without reading the same files again.
- The Windows protected input installer streams backups and batches writes
  to reduce disk operations. Administrator approval and rollback checks remain.
- Once g689 is installed, selecting Update now for a future Windows release
  verifies the downloaded archive and staged files before pausing shared input.
  If verification fails, the existing connection stays active.

Ubuntu users on g678 or earlier should install the official 0.9.4 g679
bridge first. Users on g679 or later can update directly to g689.
