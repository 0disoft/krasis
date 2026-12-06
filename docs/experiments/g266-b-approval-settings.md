# g266: Save preferences and verify pre-sign-in approval on device B

Confirmed `startup_read` failure of B g265. I reproduced the path where the default settings file is not
saved on a PC that has never changed settings and fixed it in g266. Normal app startup saves preferences
only when the file does not exist, and the approver/service does not create files or fix corrupted
settings. It is still unconfirmed whether this was the case for B. A has delivered the g266 update.
Approval retesting is done only once in the order given below.

1. Please specify the actual executable folder of the current `krasis.exe` as `$krasisBundle`. Please
   check `BUILD.json` generation `266`, revision `1a78b344847dc4efbc7710b8129913dc408e1558`, and compare
   your actual SHA-256 with the independent values below and `SHA256SUMS.txt`.

| File | SHA-256 |
| --- | --- |
| krasis.exe | 2c57701bf7b91e6302074282a98af95f786b75518aade4bf7337a92792d38f3d |
| krasis-agent.exe | a2d79a76f8ac638546d6aa4279ced656ecb28fce0e692f9a4b2edcddb366f554 |
| krasis-cli.exe | 6f795f384a2a06ed977bfa722f0fdc60c9132d0c42883aad6adf4d2213f765e1 |
| krasis-install.exe | 18dd3c27dabf355cc698c72aadd3a8689fe6edf4f091a17687a4017195f1ccca |

2. Check `version --json`, `doctor --json`, and `status --json` with CLI in the same folder. Check
   UI·agent g266, `healthy`, `PROTECTED`, service Running/Automatic, A and `CONNECTED` and reconnect
   `SAVED`. If it doesn't fit, don't run it and report the discrepancy. Do not repeat
   disconnection/safe-stop/installation.
3. Before executing the approval, note the time of UTC and the existence of
   `%ProgramFiles%\Krasis\LOGIN-GRANT.json` and `LOGIN-GRANT.pending`. Do not delete existing approvals or
   transactions. Verify as an administrator on the account currently using Krasis and run the below only
   once. Do not select a different administrator account.

   Before execution, check that `%LOCALAPPDATA%\Krasis\launch\settings.json` exists and that
   `schema:krasis.app-settings/v1`, `startAtLogin:true`, and `autoUpdate` are real booleans. For
   `resume.json`, the actual saved alias must be `A` and manualStop must not be true. Do not print
   fingerprint·SID·path in your answer. If the file is missing, damaged, or turned off, do not approve it
   but report only that item. Do not bypass by toggling settings, editing files, or changing ACL.

```powershell
$krasisApprovalStart = [DateTimeOffset]::UtcNow
$krasisApproval = Start-Process -FilePath (Join-Path $krasisBundle 'krasis-install.exe') `
    -ArgumentList @('--prepare-login','A') -WorkingDirectory $krasisBundle `
    -Verb RunAs -WindowStyle Hidden -PassThru
$krasisApproval.WaitForExit()
$krasisApproval.Refresh()
$krasisApproval.ExitCode
```

4. Read `%LOCALAPPDATA%\Krasis\diagnostics\login-configuration-latest.json`. Check if `time` is after this
   start time and the new receipt is `action:prepare`. Report only `result`, `stage`, `win32Error`, and
   `win32Known`. Even if you do not receive the stdout result JSON, you can confirm this receipt. If there
   is no new file, report it as unconfirmed and do not use the old file as this result. Don't look for
   files in other account profiles.
5. If the exit code 0·receipt result 0·stage complete, check that there are no fields
   `schemaVersion:krasis.login-grant/v2`, `alias:A`, and `expiresAt` in the approval file and that there
   is no pending. If there are any discrepancies, do not report success. If it fails, preserve the steps
   and numbers and do not bypass by rerunning, reinstalling, changing settings, deleting transaction, or
   modifying ACL. Error 0·known false is the original error number undetermined.
6. Check `doctor --json`, `status --json` again and run `diagnostics send A --json` with the same g266
   CLI. Send confirm SENT to `diagnostics status --json`. Please check whether time/result of
   `loginConfiguration` in the new support matches this receipt. Installation `installation` is a record
   of other operations.
7. Please organize version, file verification, this approval termination code, receipt's
   time/result/stage/Win32, approval and pending existence, final connection, and diagnostic transmission
   in your answer.

Do not automate automatic reboot, PIN·Password entry or collection, or Computer Use·UI automation. Please
report separately the success of saving the authorization and the success of the connection before logging
in after the actual reboot.
