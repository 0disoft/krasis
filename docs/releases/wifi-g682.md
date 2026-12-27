## Krasis Wi-Fi Preview g682 · 0.12.0 candidate

- After a full TCP timeout on the same network, Krasis can stop waiting on
  the old IP sooner when discovery returns a usable alternative. In-progress
  authentication retains its original deadline.
- Recovery now distinguishes discovery, identity verification, authentication
  failure and address save failure. A new address must still pass peer checks.
- Timing was tested with simulated address changes. Real Wi-Fi behavior and
  the previous mixed-load latency targets remain unverified for this build.
  Older Ubuntu installations should follow the g679 bridge procedure.
