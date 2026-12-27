## Krasis Wi-Fi Preview g680 · 0.10.0 candidate

- Diagnostics distinguishes request-to-grant samples from incoming input queue wait.
  Queue wait is displayed as a bucket limit across peers since the agent started.
- Install g679 first. Older Ubuntu automatic installers cannot select 0.10.0.
  If the bridge was missed, install the verified release package manually.
- A simulated 1.35-second receiver stall with repeated clicks still causes
  disconnections in local tests. This candidate does not resolve that issue.
