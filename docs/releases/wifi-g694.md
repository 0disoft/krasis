## Krasis Wi-Fi Preview g694 · 0.16.0

- After a preloaded Windows update verifies the installation and the new
  agent, Krasis can reconnect to the previously trusted peer before opening
  the management window. Opening the window does not repeat a request
  already accepted or awaiting confirmation.
- The Windows installer verifies the embedded agent and input service in
  parallel. Both files must still pass their integrity checks.
- Update diagnostics now record when the verified agent is ready for
  early reconnection.

Ubuntu users on g678 or earlier should install the official 0.9.4 g679
bridge first. Users on g679 or later can update directly to g694.
