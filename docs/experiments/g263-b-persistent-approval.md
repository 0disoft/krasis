# g263: Migrate pre-sign-in approval on device B to a persistent grant

Please check B's Krasis g263 update/Protected Input status and convert the existing limited approval to a
new permanent approval. A has already delivered the g263 bundle. You can proceed with the CLI and
installer in the running app folder without the product source code.

1. Specify the folder in the full path of running `krasis.exe` as `$krasisBundle`. `BUILD.json` must be
   generation `263`, revision `6b70515db2ed8794dad9a1dcabf7e2088c2265af`.
2. Yes, check the actual EXE hash against the independent values below and `SHA256SUMS.txt`.

| File | SHA-256 |
| --- | --- |
| krasis.exe | 9af6691050f990142e50180589c2e0d8d0f518fccf94f7084ed45ae06361a996 |
| krasis-agent.exe | 3fb6ccc91cea59cd47b1886b84ffa4e4310f4cbba959cb019cccf4fe8856e534 |
| krasis-cli.exe | 399357797f59ec89973146201aeb1f4ecdb3821da764bfec48a5ee5c7615b548 |
| krasis-install.exe | bbab9fa94806089ad3d54fd95aa37fc7b4377c0058acd669108cf1c6472e63cc |

3. Check `version --json`, `doctor --json`, and `status --json` with CLI in the same folder. UI·agent must
   be g263, `healthy`, `PROTECTED`, service Running/Automatic, installation agent hash match, A and
   `CONNECTED`. If it doesn't fit, stop before approval and report the actual discrepancy and diagnosis.
   Do not repeat the installation.
4. Run the below once from your current Krasis account. UAC is checked directly by Zerody. Do not
   disconnect, safe-stop, or select another administrator account.

```powershell
$krasisApproval = Start-Process -FilePath (Join-Path $krasisBundle 'krasis-install.exe') `
    -ArgumentList @('--prepare-login','A') -WorkingDirectory $krasisBundle `
    -Verb RunAs -WindowStyle Hidden -PassThru
$krasisApproval.WaitForExit()
$krasisApproval.Refresh()
$krasisApproval.ExitCode
```

5. Check exit code `0`. `%ProgramFiles%\Krasis\LOGIN-GRANT.json` must be
   `schemaVersion:krasis.login-grant/v2`, `alias:A`, `expiresAt` None of the fields. There should also be
   no `LOGIN-GRANT.pending`. Do not print or collect the entire SID·certificate·private key. If stdout
   cannot be read, classify the resulting JSON as unconfirmed and report it as an exit code and
   confirmation file confirmation result.
6. Check `automaticRenewal:true`, `expired:false` with `credential show CONNECTOR --json`. If paired with
   the opposite role, use LISTENER. Do not run `credential renew` for general certificate renewal. That
   command creates a new role key, so you'll need to pair it again.
7. Please check `doctor --json` and `status --json` again and send new diagnosis to
   `diagnostics send A --json`. Distinguish QUEUED/SENT and look up `diagnostics status --json` if
   necessary.
8. generation/revision · File check · Service · Approval termination code · v2 and no expiration · Current
   connection · Diagnosis Please organize the transmission results in your answer. If it fails, keep the
   steps and any errors you obtain, and do not delete the transaction or change the
   ACL/Registry/Certificate store.

Do not automatically reboot. Afterwards, ZeroD reboots B and checks the response of A→B with it placed on
the Windows login screen and the return to normal connection after logging in. PIN·Do not enter password,
view/record, or automate Computer Use·UI. Before testing the actual boot connection, distinguish between a
successful save authorization and a successful boot connection.

This is a one-time operation to convert a time-bound g262 grant. g263 v2 approval is maintained until user
release, and is not re-approved for normal certificate renewal or version update. Disable autostart,
manual disconnect, revoke trust, and replace key will abort the connection.
