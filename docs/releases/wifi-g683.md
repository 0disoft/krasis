## Krasis Wi-Fi Preview g683 · 0.13.0 candidate

- The workspace follows the session identity during reconnects, separately
  from the device selected locally. Recovery, diagnostics and input permission
  prompts use the same device identity.
- If registration and session information disagree, Krasis checks again and
  pauses switching. Disconnect remains available. Older agents can identify
  a device by a unique matching alias.
- Physical Ubuntu and Windows reconnects remain unverified for this build.
  Older Ubuntu installations should follow the g679 bridge procedure.
