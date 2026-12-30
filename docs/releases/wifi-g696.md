## Krasis Wi-Fi Preview g696 · 0.16.0

- Windows retries verification if it times out before the updated tray app
  can launch. Startup diagnostics now distinguish more failure stages.
- Windows input capture allows more time for the worker to start and
  authenticate under load, while respecting cancellation.
- A saved connection can now trigger workspace recovery in either direction
  between Windows and Ubuntu. Both agents must be running and the paired
  device must have input-control permission. Manual disconnects are respected.
- Windows can request that the installed Ubuntu workspace open and confirm
  when its window is visible.

Ubuntu users on g678 or earlier should install the official 0.9.4 g679
bridge first. Users on g679 or later can update directly to g696.
