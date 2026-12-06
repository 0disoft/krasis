# g269: Verify sign-in screen pointer behavior and transition to the PIN dialog

The connection was confirmed on-site at g268 before B logged in. When returning from B → A, the left
cursor for B remained, and when I moved the lock screen to the A keyboard to open the PIN screen,
subsequent A input was blocked. g269 was modified to read the cursor preparation coordinates from the
native desktop owner. The cause of PIN conversion failure is still unconfirmed, and the reasons for
startup and worker termination have been added to the diagnosis.

## B Codex Directive

Please compare the actual SHA-256 of BUILD.json generation 269, revision
`9ee7c21c92dc91d21d55291457988d15c23ddcab` and four EXEs in the currently running UI folder with
SHA256SUMS.txt and the independent values below.

| File | SHA-256 |
| --- | --- |
| krasis.exe | 97ae3f2213b6de0ad5aeaffb8e889be1bbe5a9bf5d4a9a0ea6c0249ae435037e |
| krasis-agent.exe | be2db3adacd528bb5a120943a2eabf78452f87f57fcb176b1771d71375578962 |
| krasis-cli.exe | 8a9e09f8940a444df905892d1955a8fc4676c9b474fc036de5455f1efe0ca2d8 |
| krasis-install.exe | 8ec43b8f4af125cae8998295fecc4fe90f0e334086e049850c80ce1513534870 |

Check g269·healthy·PROTECTED·A and CONNECTED, service Running/Automatic as `doctor --json`,
`status --json` in the same folder CLI. If the versions do not match, the results will be reported without
reinstallation or re-approval. Existing v2 approvals will be maintained. Before rebooting, only
startedAt·time·service· console·grant·lastWorker·lastFailure (stage, reason, Win32Error/Known) of
`%ProgramFiles%\Krasis\LOGIN-RUNTIME.json` are recorded. Computer Use·UI tool is not called.

## Zerodi Field Test

Reboot B directly once, leaving A on. At B's first lock screen, wait for the connection. Go to B with
input A, then flip the lock screen with keyboard A to open the PIN input screen. Before and after this
step, check A's mouse/click/Esc response and A's connection status separately. If possible, check whether
the cursor afterimage on the left of B disappears when returning from B to A. Only the test time,
success/failure, and device B intervention is reported, and the PIN value and input contents are not
recorded.

If that fails, log in directly to device B to restore the connection. Does not repeat reboot.

## B Codex after logging in

Reread `doctor --json`, `status --json` and the above fixed files. It only reports the startedAt and last
failed stage/reason/ numbers for this boot. If there is no reason, it is unconfirmed and the startup
failure receipt is not determined as the cause of PIN conversion failure. Check the SENT for new support
in `diagnostics send A --json` and `diagnostics status --json`. Also check that the loginRuntime in
support matches the fixed file. Manually starting services, re-approving authentication, changing security
settings, or deleting files is not possible.
