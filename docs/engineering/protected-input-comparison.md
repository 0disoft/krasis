# Deskflow and Krasis Protected Input comparison, test instructions for device B

This is to investigate the PIN input issue on Krasis g102. B(GRAM13) is Windows 26100.9457 and the
Deskflow file version is 1.26.0.0. In the g102 test, the winlogon token, SYSTEM identity, UIAccess,
session, Default desktop, message queue, hidden window, and message handling were all confirmed, but there
were 0 Esc press/release/cleanup acceptances, 5 errors, and the actual PIN window was not closed. The test
installation and certificate have already been removed. The control of PIN product is still unresolved.

The purpose this time is to **Check the actual execution conditions of Deskflow currently operating in
B**. Do not modify Krasis product code or create new input tests.

## Status confirmed so far and conditions for resumption

The first read-only check showed that `deskflow.exe` and `deskflow-core.exe` were not running, so it was
`comparison_not_ready`. Running daemons were Session 0, System Integrity RID 16384, elevation true,
UIAccess false. Do not report the daemon's permissions as the actual input worker's permissions instead.
The two processes, Krasis UI and agent, were Session 1, Medium RID 8192, elevation false, and UIAccess
false. These results do not measure the power of the g102 test child, nor do they refute past reports of
Deskflow success or verify current success.

Afterwards, in the **Not calling Computer Use** retest, it was confirmed that Zero D moved the mouse from
Deskflow A → B and closed the PIN window with Esc. B The touchpad was not used. The core PID before,
during, and after the test was the same as 21232, and while the PIN window was open, the administrator
read-only inquiry process/token session 1/1, integrity RID 16384 (System), rise true/type 1 (Default),
UIAccess true, SYSTEM true, restricted token. false, AppContainer false was confirmed. The general
authorization query failed with error 5, so we do not classify the failure as an input failure. The actual
core is 1.26.0.0, NotSigned, and SHA-256 is
`F2C8E5640081929242B3A1FEC492470EF0188AABC584ED636FF30A6171A8D99B`. Krasis was already disconnected before
the test, and B Codex did not change its settings or connection.

Deskflow's current success conditions have been confirmed. The comparison procedure below is a
reproducible record and there is no need to repeat the same Deskflow test. The following Krasis test reads
the Integrity·Elevation·UIAccess of the process token and the effective thread token from the actual input
thread without a Computer Use call and checks the Esc response in the same PIN window. This success alone
does not confirm that the cause of g102's rejection was Integrity Differences or Computer Use.

Then I also failed the g103 exam without Computer Use. Process/valid token at the time of input was System
RID 16384·Rise 1/Type 1·UIAccess 1·Session 1·Restrictions/AppContainer 0·Lookup error 0, so this failure
is due to lack of permissions. The UI tool call is not explained at fault. The actual PIN window remained
intact immediately after testing, and the timing of manual closing is unknown. Installation/uninstallation
was completed and ZeroD confirmed that Krasis connection was restored and Deskflow was released and
maintained.

Currently the next comparison is request permissions on the desktop handle.
`MSWindowsDesks::openInputDesktop` in Deskflow v1.26.0 uses `GENERIC_WRITE`, which includes
`DESKTOP_JOURNALPLAYBACK`. The explicit mask of g103 does not have this bit. The next test adds just that
one bit and retains the processing of tokens, keystrokes, and window messages. Until actual success is
achieved, no confirmation of cause or support for product PIN control will be reported.

In g104, with the same input moment token condition as the request value 171 (0xAB), 1 Esc pressed and
released each and 2 in total were accepted, and the error and result code was 0. Zero D confirmed that the
PIN window was automatically closed with a test Esc. The Computer Use·UI tool was not called. The absence
of installation, removal, and testing processes, services, installation folders, and certificates was also
confirmed. Separate manual close final confirmation and connection recovery confirmation are pending at
the time of reporting and are therefore left unconfirmed.

**B Local Esc comparison succeeds** and does not require the same exam again. The next task is to attach
verified desktop access to Go's fixed OS thread and implement the authenticated session and service's
entry/release/recovery paths. Product A → B mouse·keyboard·PIN control and administrator PowerShell paste
are not yet verified.

First, perform the agent role check below as read-only. Resume Deskflow comparison with ZeroD **After
running A and B's existing Deskflow app and confirming that the connection is ready,**. If only the daemon
is running, leave it as `comparison_not_ready` without reinstalling the service or changing the
certificate. Do not assume A's connection readiness based on the B Codex alone.

### Distinguish between two agent processes with the same name

In the current code, the resident agent owns the `Local\Krasis-Agent-v1` mutex. During connection, run the
same EXE once more in `product-crash-guard-internal` mode. This child only handles recovery pipes and does
not own a resident mutex or local API. Therefore, do not judge it as a duplicate agent failure or
terminate it just by looking at two EXE in the same session.

Target only the fixed `krasis-agent.exe` process and check PID, parent PID, session, creation time, and
actual EXE path. For this step only, narrowly determine the starting argument from memory, but do not
print or save the entire argument. The determination result only accepts the three values below.

- EXE No arguments other than path: `resident_candidate`
- There is exactly one argument: `product-crash-guard-internal`: `recovery_guard_candidate`
- Search failure or other argument: `unknown` (In case of search failure, the error number is also
  recorded separately)

Check that the guard's parent is a resident candidate for the same session, that the actual EXE path is
the same, and that the guard creation time is later than that of the parent. PIDs can be reused, so don't
confirm the relationship based solely on the parent PID. The candidate name is not a direct proof of mutex
acquisition or ownership of API. One resident candidate and one child guard are the expected configuration
in the code. If there are multiple resident candidates or no parents, report observations and do not erase
evidence by terminating or restarting the process.

Related sources: `cmd/krasis-agent/main.go`, `internal/residentagent/run.go`,
`internal/residentagent/product_runner.go`, `internal/crashguard/process.go`.

## 1. Check read-only execution status

Check processes and installed executables against only the following fixed names:

- `deskflow.exe`, `deskflow-core.exe`, `deskflow-daemon.exe`
- `krasis.exe`, `krasis-agent.exe`

If there is no process, record it as `not_running`. Don't assume runtime permissions just by looking at
installed files. Do not read startup arguments, all environment variables, general logs, process memory,
or user files other than the agent role determination above. Just check the version·SHA-256·signature
status of the file actually used by the program. If you don't get the signature status, mark it as
unverified and don't change the certificate or trust store.

In the current console session, open only the process handle `PROCESS_QUERY_LIMITED_INFORMATION` and the
token `TOKEN_QUERY` to read the metadata below. If necessary, do so locally in admin PowerShell, but do
not run SYSTEM, install services, clone tokens, or enable permissions. It can be read with a local
.NET/Win32 call in PowerShell. No separate tool installation is required.

| item | Read API or token information |
| --- | --- |
| PID·Process Session | `ProcessIdToSessionId` |
| token session | `GetTokenInformation(TokenSessionId)` |
| UIAccess | `GetTokenInformation(TokenUIAccess)` |
| Actual integrity level RID | mandatory-label `GetTokenInformation(TokenIntegrityLevel)` SID last RID |
| Whether/type of rise | `TokenElevation`, `TokenElevationType` |
| Restricted token or not? | `IsTokenRestricted` |
| AppContainer or not? | `TokenIsAppContainer` |
| Whether SYSTEM or current user | boolean only, comparing token user SID in memory |

SID · User Name · Log On ID · Do not print or save the list of permissions. For integrity RIDs, report
only the number and the `Low/Medium/High/System` classification. Fields that failed to read are marked
with `unknown` and Win32 error numbers. Please do not change the failure to `false` or `0`. Do not assume
`High/System` integrity or actual entry success based solely on the `TokenUIAccess=true` and SYSTEM
identities.

## 2. Check the actual response of Deskflow in the same environment

First, check with ZeroD whether the existing Deskflow A↔B connection is ready on the regular desktop. Use
the trust/connection already set up and do not create new connection/security settings. If you are not
ready, report `comparison_not_ready` and insufficient conditions and skip this step.

When ZeroD is ready, disconnect the existing Krasis input connection so that you do not use both the
Krasis input connection and Deskflow at the same time. Do not delete apps, services, settings, or
certificates. Without changing the existing settings of Deskflow, direct Zero D to open the same Chrome
autocomplete PIN window on B and check the response with **Move the mouse to A and press Esc once**. Do
not enter or write down your PIN. Do not capture the screen or view the text of UI while the PIN window is
open, but check the actual reaction through Zero D's on-site report.

Re-read the above metadata of `deskflow-core.exe` that was operated at that time to determine whether the
process/token conditions were the same as the initial execution. Record whether the window was actually
closed with Esc, whether the mouse was actually moved, or whether there was a manual closing. If the
target is inaccessible, leave it as unidentified. Do not substitute current success by reporting previous
successes/installed versions/calling API.

After exiting, if necessary, close the remaining windows using the B touchpad and restore the existing
Krasis connection. Restore only the connection status changed for the test, and do not touch existing
Deskflow settings or other services.

## Reporting format

1. Windows build·UBR, Deskflow File version·hash·signature status of the actual input process.
2. A table of runtime metadata for each frozen process. Distinguish between process/field absence and
   access errors.
3. Current Deskflow's A → B mouse·Esc actual result, whether or not zero D is confirmed, and when it is
   manually closed.
4. What steps failed to perform, why, and whether the original connection was restored.

This time, do not reinstall or rerun the g102 testing service or change the certificate, security update,
UAC, Secure Boot, or driver signing policies. As a result of this comparison, select the next change:
