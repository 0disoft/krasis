## Krasis Wi-Fi Preview g690 · 0.16.0

- After a Windows update, the new agent can reconnect sooner when the same
  trusted computer keeps requesting reconnection. Manual stops and input
  permissions still take precedence.
- Windows verifies startup images in parallel and avoids rereading the same
  locked agent file during protected input setup. Recovery can start while
  the workspace window opens.
- Once g690 is installed, idle Windows updates verify the signed download
  and staged files before pausing input. Both computers must still be idle.

Ubuntu users on g678 or earlier should install the official 0.9.4 g679
bridge first. Users on g679 or later can update directly to g690.
