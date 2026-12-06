# g262: Approve pre-sign-in connections on device B

Please save the connection approval before logging in to Krasis g262 on laptop B. Even if you do not have
the product source code, you can proceed with the CLI installer in the same folder as the running app.
This directive is based on g262; do not apply to other versions.

A has completed updating the g262 app/Protected Input and storing the authorization for peer alias B.
I also sent a g262 automatic update from A to B. B, check your actual status. I haven't done an actual
reboot test yet.

## 1. Check actual distribution and installation

- Look up the full path to the running `krasis.exe` and specify the folder as `$krasisBundle`. Do not
  randomly select the old `dist` folder or the folder in the recovery CLI.
- Check generation `262` and revision `f9c967ada38e418ccd5b542b549e6216b34e2322` in `BUILD.json` in the
  same folder.
- Compare the actual SHA-256 in your file with the independent values below and `SHA256SUMS.txt`.

| File | SHA-256 |
| --- | --- |
| krasis.exe | ad8736fa822058daa38616b288074ff716d73ef1593d14b36e4854c878f3560a |
| krasis-agent.exe | fa902535ed2bc8a5d3168ce6639b303df51ec1e9fd573d2add52d68c663ac9d7 |
| krasis-cli.exe | 0b3003cfeab183d75e5d2690f7a0d5e95596b90f49712a5a59a0131e3ede5fe8 |
| krasis-install.exe | c4481ccd77f3f1994723b73bbe703a7b86386026d943309d379e30c746bbc828 |

```powershell
& (Join-Path $krasisBundle 'krasis-cli.exe') version --json
& (Join-Path $krasisBundle 'krasis-cli.exe') doctor --json
& (Join-Path $krasisBundle 'krasis-cli.exe') status --json
Get-Service KrasisInput | Select-Object Name,Status,StartType
```

CLI·UI·Check whether the actual agents are all g262. `doctor` must be `healthy`,
`installedAgent.state:VERIFIED`, `service.state:RUNNING`, `service.pathStatus:MATCHED`,
`agentLocation:PROTECTED`, `protectedInput:CONFIGURED`. The service must have startup type `Automatic`,
connection `CONNECTED`, and peer alias `A`. Check the installed
`%ProgramFiles%\Krasis\Input\krasis-agent.exe` hash with the agent value above, and check the input image
hash with `INPUT-INSTALL.json` in the same folder.

If different, do not proceed with approval and report the discrepancy and diagnosis. If the installation
is already correct, do not repeat `--install`. The Run when Windows starts option must be turned on. Do
not execute disconnect or safe-stop before approval as they will break any saved reconnections.

## 2. Approval once with administrator confirmation

Run the following command from the same Windows account that currently uses Krasis: Please check UAC
directly with ZeroD, and do not run it using another administrator account.

```powershell
$krasisApproval = Start-Process -FilePath (Join-Path $krasisBundle 'krasis-install.exe') `
    -ArgumentList @('--prepare-login','A') -WorkingDirectory $krasisBundle `
    -Verb RunAs -WindowStyle Hidden -PassThru
$krasisApproval.WaitForExit()
$krasisApproval.Refresh()
$krasisApproval.ExitCode
```

Check exit code `0`. If you can get stdout, also check `krasis.login-configuration-result/v1`, `code:0`,
and `state:configured`. If stdout cannot be obtained using the above method, report JSON as unconfirmed.

Read `%ProgramFiles%\Krasis\LOGIN-GRANT.json` to schemaVersion, alias `A`, createdAt, expiresAt,
allowInboundControl to see how long it is valid and what it is approved for. `LOGIN-GRANT.pending` should
not exist. Do not print the entire SID·certificate·private key. Please check again services
Running/Automatic, `doctor`, and `status`. Do not report saving the authorization file as a success to the
physical device of the connection before logging in.

## 3. Diagnostic transmission and follow-up testing

```powershell
& (Join-Path $krasisBundle 'krasis-cli.exe') diagnostics send A --json
```

Distinguish between `QUEUED` and `SENT`, and check with `diagnostics status --json` if necessary. Organize
the results of generation/revision·Hash matching·Installation status·Approval termination code·Approval
expiration·Final connection·Diagnosis transmission into a response to be delivered to A. If you fail,
preserve the steps and any errors you obtain. If approval fails, do not repeat execution, delete
transaction, or change registry/ACL/security settings.

Do not automatically reboot. After confirming approval on both sides, Zero D reboots B and places it on
the Windows login screen, and checks A's response by moving the mouse and pressing Esc instead of the PIN
value. After logging in, check to return to normal connection and input. Subsequently, the A reboot test
will be conducted separately. PIN·Do not enter, read or collect passwords and do not invoke Computer
Use·UI automation. When reverting approval, use `--disable-login` in the product installer as
administrator confirmation.
