# Start Krasis at Windows login

Use the start-at-login checkbox in the app. It is enabled by default. After sign-in, the user's Run entry invokes the fixed recovery CLI and starts the last verified Krasis version in the tray. Updates preserve the registered path and do not change how the protected-input service starts.

Krasis stores the last connected peer's alias and fingerprint in a private user file. It reconnects at login only when both still match the current pairing and the resident agent is in `LOCAL`. The GUI and CLI share this state. An explicit disconnect clears the saved peer, while a normal stop or update preserves it. The management app does not start on the pre-login Windows lock screen.

The experimental g263 pre-login path uses an automatic service with separate administrator consent. After installing g263 on both machines, run `krasis-install --prepare-login PEER` once on each PC with its existing peer alias to create an approval that remains until revoked. Certificates renew automatically with the existing role keys. g262's expiring approval must be explicitly upgraded once. See [ADR 0070](../adr/0070-persistent-login-approval-and-renewable-role-keys.md) for validation and revocation.

The settings screen reports registration failures. If saving settings fails, Krasis restores the preceding Run entry. Disabling the option survives version updates.

When enabled, a scheduled task under the signed-in user runs the fixed CLI's `app ensure --json` once a minute. It does not start another process while the agent responds or while another instance still holds its lease. If neither condition holds, it can restore the last verified app in the tray. It stops if the path was modified or settings cannot be read. `safe-stop` suspends recovery until the app is opened again or the next login starts it. Turning off start-at-login removes the task. Closing the management window while keeping the resident agent does not cause the window to reopen.

The task requires no administrator password. If a same-named task uses a different target, account, privileges, or interval, Krasis reports failure without overwriting it. A registration failure does not end an active input connection.

The Start menu shortcut also uses the fixed recovery CLI. Running an older version does not replace its newer launch record. A verified unchanged shortcut is not rewritten each time. When started from a terminal-managed process group, Krasis uses a user-session launch path that can outlive the terminal. If it cannot use that path, it does not report a successful launch.
