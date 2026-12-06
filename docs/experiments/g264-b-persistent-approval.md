# g264: Migrate pre-sign-in approval on device B to a persistent grant

Please check B's Krasis g264 update/Protected Input status and convert the existing timed approval to a
new permanent approval. A has already delivered the g264 bundle. You can proceed with the CLI and
installer in the running app folder without the product source code.

1. Specify the folder in the full path of running `krasis.exe` as `$krasisBundle`. `BUILD.json` must be
   generation `264`, revision `d5101d7803707297873399b5cc0ddb03a44e3dfa`.
2. Yes, check the actual EXE hash against the independent values below and `SHA256SUMS.txt`.

| File | SHA-256 |
| --- | --- |
| krasis.exe | feb16d75e70aedeb28fde87ba8cc9e04783f6b32b8ede4088c5eebc597f70152 |
| krasis-agent.exe | 35da4afe1de89ea19dc01f21f36061265ad813085f848e6f9dfee289a9c0bbb6 |
| krasis-cli.exe | 330c47a85ff7be0915123f25062186c9f10bc8b2df001ec99a733a6c4d9258c5 |
| krasis-install.exe | b61f637546bcbede2f1445905b01398ba210c1770e1fbb484057198ae5f30844 |

3. Check `version --json`, `doctor --json`, and `status --json` with CLI in the same folder. UI·agent must
   be g264, `healthy`, `PROTECTED`, service Running/Automatic, installation agent hash match, A and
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

This is a one-time operation to convert a time-bound g262 grant. g264 v2 approval is maintained until user
release, and is not re-approved for normal certificate renewal or version update. Disable autostart,
manual disconnect, revoke trust, and replace key will abort the connection.
