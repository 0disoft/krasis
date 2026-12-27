## Krasis Wi-Fi Preview g681 · 0.11.0 candidate

- The regular input receiver can retain a click pair and a key pair after a
  movement burst under queue pressure. Inputs still dispatch in order. The
  queue saturation timeout and connection watchdog are unchanged.
- This reduces disconnections in a simulated receiver stall. A blocked
  receiver can still delay clicks. Physical devices have not been verified.
- The file pacing experiment is test-only. Existing transfer behavior remains
  in effect. Follow the g679 bridge procedure for older Ubuntu installations.
