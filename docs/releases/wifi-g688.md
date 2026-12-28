## Krasis Wi-Fi Preview g688 · 0.16.0

- On Windows, an update that hands off an existing connection now requests
  reconnection as soon as the agent and saved peer are verified. Start menu
  and automatic startup registration no longer delay that first request.
- The first attempt reuses the completed agent startup check. Pending input
  installation and user approval still take precedence.

Ubuntu users on g678 or earlier should install the official 0.9.4 g679
bridge first. Users on g679 or later can update directly to g688.
