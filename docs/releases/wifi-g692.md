## Krasis Wi-Fi Preview g692 · 0.16.0

- Windows now checks the current and replacement protected-input files
  in parallel before switching directories. Both checks must succeed.
- Once g692 is installed, automatic Windows updates can prepare the next
  app while the computers stay connected. The agent checks both computers
  for inactivity again before pausing input. New activity defers the update.
- When upgrading from g691, only manual updates can preload the new app.

- Under input pressure, a stale wake signal no longer flushes mouse movement
  early. A following key, click or wheel event still releases it immediately.

Ubuntu users on g678 or earlier should install the official 0.9.4 g679
bridge first. Users on g679 or later can update directly to g692.
