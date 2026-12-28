## Krasis Wi-Fi Preview g691 · 0.16.0

- Windows prepares the protected-input backup and replacement files in
  parallel. Both copies must pass verification before the service switches.
- Once g691 is installed, a manual update on an active Windows connection
  can load the next app and verify its files before pausing input. The app
  checks the paired computer and file activity again before disconnecting.
  The upgrade from g690 still uses the earlier launcher.
- Windows diagnostics now distinguish the request for administrator
  approval, installer launch and return, and agent startup.

Ubuntu users on g678 or earlier should install the official 0.9.4 g679
bridge first. Users on g679 or later can update directly to g691.
