# g138: Update Protected Input on device B and revalidate the PIN dialog

Deliver this entire document to B notebook Codex. There is no need for the Krasis source repository. The
values below are confirmed by calculating each of the four EXEs as SHA-256 after completing the g138
build in A. g138 delivery, B installation, and actual PIN control have not yet been performed at the time
of writing this document.

## Goals and Distribution

To ensure that A's mouse and keyboard work in B's Chrome autocomplete Windows PIN window, update g138's
Protected Input installation once and check the actual input. Do not modify the product code or replace it
with a different version.

- generation: `138`
- revision: `c3566d86d2066e8645fe567354966ce4bb356aa7`
- Distribution nature: Unsigned development bundle. SHA-256 Do not treat matches as code signatures.

| File | Independent SHA-256 |
| --- | --- |
| `krasis.exe` | `09eed6e4fa317bb5d5407091dc43588f9c979249a171f2c9af969b3876c8a70c` |
| `krasis-agent.exe` | `87dbf6a9ad9728d82a6c3680c0a70fb3b4c8a39e13d60b23bb02f15534e3be72` |
| `krasis-cli.exe` | `5f2d4797e95837a04ac9891a61c7800e6e0a7fb245cb4ccf2e30bd2d5f2f29c8` |
| `krasis-install.exe` | `811e9dfbedf47bd60698364a630f10710ee797ce5e2c43c8f6d8dbc237afee12` |

## Execution order

1. Check the running `krasis.exe` physical path of the current user session as read-only. Compare
   `BUILD.json`, yes EXE, and `SHA256SUMS.txt` in that folder with the values above. If g138 is not
   delivered yet or the path is ambiguous, please let us know instead of starting the installation. The
   default A delivery method is device updates. Don't manually find the old installer.
2. Preserve `doctor --json`, `status --json`, and `version --json` with CLI in the same folder. Read-only
   check if the existing protected installation is of a different version or if the actual agent is
   PORTABLE.
3. Make sure `disconnect --json` in the same CLI is code 0 and status is LOCAL. If it fails or is FAULTED,
   do not proceed with the installation and send diagnostics.
4. Instruct Zerody to press **Shut down the management app and keep the agent** on the B tray once. After
   checking for the absence of the UI process, run `safe-stop --json` from the same CLI and check whether
   the product agent process in the same session is also terminated. If you install with the UI alive,
   automatic recovery may turn the agent back on. If a process remains, do not bypass it by force-quitting
   it or repeating the installation.
5. Run `krasis-install.exe --install` and **Just once with administrator privileges** in the same folder.
   Obtain consent from ZeroD's Windows administrator, and save stdout·stderr and exit code locally in B.
   The execution method must be administrator PowerShell, calling a single fixed command. When the
   administrator window pops up, tell them that they can consent with the B touchpad rather than relying
   on the A input.
6. Check all actual exit codes 0, JSON `code:0`, `state:installed`, `diagnosticSaved:true`,
   `diagnostic.result:0`, `stage:complete`. The latest support for installation time/result should match
   this run. Past g118 receipt is not evidence of successful installation. If JSON is absent, output is
   incomplete, or fails, stop taking the PIN test.
7. Read-only check that `KrasisInput` is Running, that agent SHA-256 in the fixed installation location
   matches the g138 agent value above, and that the input image matches the installation manifest.
   Manually starting the service, repeating reinstallation, deleting transactions, registering
   certificates, and changing ACL/UAC are prohibited.
8. Re-open `krasis.exe` in the same g138 folder as **general permissions**. Check the UI·agent version
   matches in CLI version and connect with A. Check the `agentLocation:PROTECTED`,
   `protectedInput:CONFIGURED`, installation agent verification, service running, and path consistency of
   `doctor --json`. After connecting, also check `status --json` and `inputBackend:PROTECTED`. This is a
   path selection, not PIN control success itself.
9. Instruct ZeroD to first check A→B movement/click/keyboard and B→A return. Only when normal, open B
   Chrome's existing PIN window directly, then open **A Close with keyboard Esc** and then open it again
   to test **A Click Cancel with the mouse**. Do not invoke Computer Use·UI automation during the exam.
   PIN Do not input/collect/collect screenshots/window text/key input contents/clipboard contents.
10. Check the actual window response, whether the connection is maintained, and whether the B touchpad or
    built-in keyboard is engaged. If this fails, record the time when the window was closed on device B as
    reported by Zero D. Run new `diagnostics export --json`, `diagnostics send A --json` with the same CLI
    and check the SENT of `diagnostics status --json`. Do not use QUEUED as transfer completion.

## Failure and reporting

Do not automatically rerun a failed installation. Keep the created service, installation file, and
transaction as is, and if possible, only restore the existing connection with a verified g138 general
permission app. Connection recovery is separate from PIN control recovery.

In the report to be sent to A, please include generation, revision, four hash matches, actual installation
exit code, fixed status/step/Win32 error in final JSON, service status, installation agent hash match,
doctor's protection path, status's actual selected path, field results of each of the two PIN tests, time
of manual intervention, new diagnostic transmission status, and final connection status.
PIN·Password·Window content·SID·Actual user path·Command line Do not report the original text. Steps that
require B's administrator consent and procedures other than actual PIN on-site confirmation are to be
performed by Codex.
