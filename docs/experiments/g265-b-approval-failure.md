# g265: Identify the stage of pre-sign-in approval failure on device B

The cause of g264's authorization exit code 3 is still unknown. g265 saves the failed steps of an
acknowledgment run and any Win32 errors it captures to stdout and a separate diagnostic file. A has
delivered the g265 update. Approval retesting is done only once in the order given below.

1. Please specify the actual executable folder of the current `krasis.exe` as `$krasisBundle`. Please
   check `BUILD.json` generation `265`, revision `86b7e67e2e6af30568727b4eed2503418e688d4c`, and compare
   your actual SHA-256 with the independent values below and `SHA256SUMS.txt`.

| File | SHA-256 |
| --- | --- |
| krasis.exe | 4aa99d4578ce48d3c1b7850e70c3d7f2a94c9aaa18387a5b042df440ffd0ee7c |
| krasis-agent.exe | b9c1dad707feee99463a1619ef9b1857e511447c631aa35f9d3ace7d4205cf20 |
| krasis-cli.exe | 26fb312c0a269a4673e3591a3226a848846413983023ad023605378c2dd9c109 |
| krasis-install.exe | bfe26986d810a38a39faf2eb7efe0eaa4922cce0c83cb4b88b2cf78418ac445d |

2. Check `version --json`, `doctor --json`, and `status --json` with CLI in the same folder. Check
   UI·agent g265, `healthy`, `PROTECTED`, service Running/Automatic, A and `CONNECTED` and reconnect
   `SAVED`. If it doesn't fit, don't run it and report the discrepancy. Do not repeat
   disconnection/safe-stop/installation.
3. Before executing the approval, note the time of UTC and the existence of
   `%ProgramFiles%\Krasis\LOGIN-GRANT.json` and `LOGIN-GRANT.pending`. Do not delete existing approvals or
   transactions. Verify as an administrator on the account currently using Krasis and run the below only
   once. Do not select a different administrator account.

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
6. Check `doctor --json`, `status --json` again and run `diagnostics send A --json` with the same g265
   CLI. Send confirm SENT to `diagnostics status --json`. Please check whether time/result of
   `loginConfiguration` in the new support matches this receipt. Installation `installation` is a record
   of other actions.
7. Please organize version, file verification, this approval termination code, receipt's
   time/result/stage/Win32, approval and pending existence, final connection, and diagnostic transmission
   in your answer.

Do not automate automatic reboot, PIN·Password entry or collection, or Computer Use·UI automation. Please
report separately the success of saving the authorization and the success of the connection before logging
in after the actual reboot.
