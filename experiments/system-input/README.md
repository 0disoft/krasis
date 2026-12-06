# SYSTEM Input Test — B Codex Task Instructions

In g98, the PIN window failed to close with just a UIAccess·Input Desktop connection. This test compares
the path where the administrator-installed **One-time LocalSystem service** launches the SYSTEM·UIAccess
test process in the current console session. The service and input process are the same EXE. g99 failed to
test input because service startup failed with error 740. The following test piece modifies the service
execution manifest to `asInvoker / uiAccess=false`. The UIAccess of the child token is explicitly set by
the service, and it is checked again whether it is actually granted right before input. Existing
`krasis.exe`·Agents maintain normal privileges. There is no remote connection to the exam itself.

g100 succeeded in starting the service, but there were 0 Esc acceptances, 5 Win32 errors, and the PIN
window remained. g101 clones the current console session's `System32\winlogon.exe` token, like Deskflow,
instead of the service's own token. It verifies the token's SYSTEM identity and session, and does not
change the original session. This path also passed UIAccess·Session·Desktop checks in B, but there were 0
Esc accepts, 5 errors, and PIN windows were retained. g102 creates a desktop message queue and **A window
that is never displayed or activated** while maintaining the same token path, and sends Esc pressed and
released events one by one while processing its own messages. If token selection or window preparation
fails, there is no fallback to the previous path.

The g103 measurement test maintains the same input path and further verifies whether the integrity of the
actual input moment RID·rises. Deskflow's same PIN window control succeeded in a retest without Computer
Use under the following conditions: System RID 16384·elevated true·UIAccess true. The integrity RID of the
existing g102 child has not been measured, so the cause of the failure cannot be determined yet.

In the g103 retest, the input moment was System RID 16384·Rise 1·UIAccess 1·Session 1, but the Esc
acceptance was 0 and the error was 5. The Computer Use·UI tool was also not called. The g104 test
preserves the token and key events and adds only one bit, `DESKTOP_JOURNALPLAYBACK`, to the request
permission on the desktop handle. This is a permission included in Deskflow's `GENERIC_WRITE` but missing
in g103. It does not change system security settings or desktop ACLs, and does not install any journaling
hooks. Actual success is yet to be confirmed.

**Do not invoke Computer Use·UI Automation·Screen Capture·Window Text Inquiry until the end of the exam.**
PIN Window and Esc responses are directly checked by Zero D. The resulting JSON and service status are
only retrieved from the terminal. Read all instructions before starting the service, and check the actual
reaction and read the results.

The g104 instrument update delivers comparison tests in a bundle of six files compatible with existing
receivers. The EXE file name remains `KrasisUIAccessProbe-TESTSIGNED.exe` for receiver compatibility.
Please follow these instructions as the execution/installation method is different from the general user
test of g98. g104 EXE SHA-256 is `a42cdc98adee2ed122b0fc3752750264cbf9a0d0fc6a6f20aac122a2fe49a349`,
certificate fingerprint is `272C0E5A14037879CB5C50148C82639D27380C40`. Expiration is 2026-10-07 13:35:50
UTC. Before installing B, compare it with the separately delivered value of A. The test source revision
`5d4eaee0dc55` is the build record of A, and in B, it matches the test product with the above file hash.
Source revision is not estimated based on file hash alone.

The test only checks the Default Desktop of the session, such as the actual front
`CredentialUIBroker.exe`, and sends Esc once. PIN·Window text·Clipboard·Do not read or write screen. The
SYSTEM process does not display or activate any windows. Staged hidden windows are removed after
processing a single input message and before recovering the desktop. The results are saved as JSON with
only fixed codes and numbers.

## Run from B

1. In the actual update folder of the running Krasis, check the six files Exam EXE·Public
   Certificate·Fingerprint Record·This Notice·`install-test.ps1`·`remove-test.ps1`. Matches **EXE SHA-256
   and certificate fingerprint separately delivered by A** with the file and the signer. Do not install
   the certificate solely relying on the fingerprint records in the folder.
2. Open Administrator PowerShell as B's current console user, read the two scripts, and run them.

   ```powershell
   & (Join-Path $artifactDirectory 'install-test.ps1') -ArtifactDirectory $artifactDirectory `
     -ExpectedSHA256 '<EXE SHA-256 from A>' -ExpectedThumbprint '<certificate thumbprint from A>'
   ```

   The EXE is installed in `C:\Program Files\KrasisSystemInputTrial`. The installation script does not
   start any services or input tests. After installation, check the signature `Valid`.
3. Prepare to pop up the PIN window and run the following command once locally on B:

   ```powershell
   Start-Service KrasisSystemInputTrial
   ```

   If the service starts with an error, immediately check the error code and service status and stop. If
   there are no process, execution display, or result files, the input testing step has not been reached.
   In this case, we do not wait 130 seconds or estimate the effect of PIN input.

   In **2 within minutes** B, click Chrome Autocomplete to open the Windows Security PIN window. Do not
   enter your PIN. Test Check on-site whether Esc closed the window.
4. Read `Program Files\KrasisSystemInputTrial\result.json` and `service-result.json`. Code, `system`,
   `consoleSession`, `desktopBound`, `alreadyDefault`, `inputAttempted`, `accepted`, `win32Error`,
   `releaseAccepted`, `tokenInspected`, `uiAccess`, `tokenSessionMatches`, Report `winlogonTokenLaunched`,
   `queueReady`, `hiddenWindowCreated`, `messageHandled`, `downAccepted`, `upAccepted`, and actual PIN
   window responses. `accepted` is the acceptance sum of the two press and release calls, and
   `releaseAccepted` is the additional cleanup call after the release failure. `winlogonTokenLaunched`
   means child creation success only in service results. The `uiAccess`·Desktop·input value of the service
   is the state of the service itself. The actual value of the input child is checked at `result.json` and
   is not combined with the service value. The `reportProcessToken` of the new measurement is the process
   state at the moment of writing the results. `inputTokenCaptured`, `inputProcessToken`,
   `inputEffectiveToken`, and `inputEffectiveTokenSource` are the values read from the input callback.
   If it does not reach the callback instrumentation, it is `inputTokenCaptured=false` and the input token
   field is null. If captured=true is interrupted by target revalidation after measurement,
   inputAttempted=false may be present. Report `integrityRid`, `elevated`, `elevationType`, `uiAccess`,
   `session`, `restricted`, `appContainer`, `queryError` for each token. The status value 0/1 is
   false/true, where null is a value that was not queried or failed. `queryError` is the first lookup
   error number. If the valid token source is `process`, there is no thread impersonation token, so a
   process token was used. If the valid token source is `thread`, the thread token was read. In case of
   error, it will be left as `unknown`. In particular, check the input instantaneous RID of `result.json`.
   Also report `configuredDesktopAccessMask`. The value of the g104 test is 171 (0xAB), which is the g103
   request value 139 (0x8B) plus only the input playback access bit 32. This field is a compiled request
   setting and does not mean that the service entered it from the desktop. `code=0` is a candidate for
   closure and requires actual screen confirmation. `4` fails to accept input, `5` shows window still
   open, `2` has no UIAccess, and `3` has no target. If the service code is `20~31`, the
   session·token·create·abort·timeout step failed. `32` is a fixed winlogon token
   selection/verification/replication failure. `33~37` is a failure in the message window registration,
   creation, transmission, waiting, and removal steps. Do not determine a specific cause, such as UIPI,
   based on the Win32 error number alone. If there is no input result file, the service result and file
   absence are reported as is.
5. Only after checking the results, close the PIN window with the B touchpad if necessary. Separates the
   timing of manual closure from the outcome. Remove it from Administrator PowerShell.

   ```powershell
   & (Join-Path $artifactDirectory 'remove-test.ps1') -Thumbprint '<certificate thumbprint from A>'
   ```

   Check whether the service/process/installation folder of the path and the corresponding fingerprint of
   Root/TrustedPublisher have disappeared. Read the resulting JSON before stripping and report only the
   numbers you need. It does not remove Krasis main body, other certificates, or other services.

## Scope and Limitations

The service is started manually and there is no automatic restart or startup program registration. You can
only run it once per installation. The target wait is 120 seconds, and the total lifetime of children
owned by the service is 130 seconds. In the event of a service termination, crash, session/user change, or
timeout, the children of the Job owned from the time of creation are terminated. Only administrators or
SYSTEM are allowed to set up services, modify files, start, and stop services. There is no input or remote
IPC passing to other executables, commands, sessions, or PIDs.

The success of this test is evidence of a local Esc path. A→B mouse/keyboard, administrator PowerShell,
actual PIN input, and recovery during product update require separate verification. For Windows 10 and
above only.
