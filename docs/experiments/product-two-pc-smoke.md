# Manual smoke test on two Windows x64 PCs

This bundle is for development testing only, not an installer or code-signed full release. It is intended
for direct verification on Windows x64 and does not guarantee compatibility with all Windows versions.
There is no need to install a Go or C compiler on the test PC. The only files included are CLI, agent,
connection management GUI, this guide, BUILD.json and SHA256SUMS.txt. Does not include equipment keys or
tokens.

## 1. Prepare both PCs

Copy the same ZIP to both PCs and unzip each to a new folder. Do not execute directly within ZIP. Do not
mix with the existing Phase 0 launcher/lab bundle. Divide the two PCs into A and B. Before execution,
compare SHA-256 in the received ZIP with the value provided during build. You can check it as
`Get-FileHash .\krasis-windows-x64-smoke.zip -Algorithm SHA256` in PowerShell. SHA256SUMS.txt is intended
to check for corruption in unzipped files and is not a replacement for code signing.

If execution is blocked due to an unsigned program warning or organizational security policy, check the
blocking details. Do not turn off Defender, SmartScreen, or organizational policies. Administrator
privileges are not used in this step.

## 2. Run the connection management window

Double-click `krasis-control.exe` on each PC. If there is no agent, the agent in the same folder is hidden
and executed, and if a compatible agent already exists, it is reused. There is no need to maintain a
PowerShell window. If automatic preparation fails, make sure you have unzipped the entire ZIP to a new
folder and click `Refresh`.

You can run the agent manually from PowerShell only when you need to diagnose a problem.

```powershell
.\krasis-agent.exe
```

The window may remain running without any message. Keeping that window open, open a new PowerShell window
in the same folder and run the following command:

```powershell
.\krasis.exe status
```

If this is the first run, check if the status is `LOCAL`. A manually executed agent can be stopped with
Ctrl+C in the corresponding window. The first run creates the device identity and local control file of
the PC in `%LOCALAPPDATA%\Krasis`. Do not copy or share this folder, key, token, or certificate store to
another PC. Even after termination, the device identity and trust information remain. If there are
previous experiment records, the files are randomly deleted and not initialized.

## 3. Check and stop before connecting

For devices that have already completed pairing and connection settings, simply double-click
`krasis-control.exe`. Select a partner from the device list and press `Connect` or `Disconnect`. The
status is updated periodically. Closing the window does not terminate the agent or connection. Use
`Disconnect` before termination. If registering for the first time, press `Create PIN` on the left PC and
`Find nearby devices` on the right PC. Select a partner from the list and enter the 6 digit PIN of the
left PC to register the device, save the basic left and right layout, and start the connection. The PIN is
used only once for 2 minutes, and if it is incorrect, a new PIN starts after 30 seconds. This registration
allows mutual keyboard and mouse control between the two PCs. Do not re-register existing devices. When
the Windows firewall permission screen appears, check whether it is a trusted private network. The program
does not arbitrarily change security policies or firewall rules. Only devices waiting for registration are
searched. Unpack the new ZIP into a new folder rather than overwriting the existing files. Existing agents
without a lifecycle API are reused. Lifecycle support Older generations are safely replaced only when
there is no connection or pairing. Since the existing `%LOCALAPPDATA%\Krasis` is maintained, there is no
need to re-enter pairing and connection settings.

Below is an alternative path to diagnosis using the existing CLI when automatic search does not work.
Check the IPv4 address of the Wi-Fi adapter with `ipconfig` on each PC. After checking the `status`
results of the two PCs, the Wi-Fi IPv4 address, and whether B is placed on the left or right of A, proceed
with pairing. Do not run `pair listen`, `pair dial`, or `connect` at this stage. Even if it is the same
Wi-Fi name or band, communication may be blocked due to AP isolation or guest network policy.

The next step follows the product pairing flow to perform explicit port selection, user confirmation on
both sides, and connection setup. This bundle does not change firewall rules, autostart, or service
registration. Before the actual input test, first check whether the agents on both PCs can be stopped. Do
not use the administrator app or lock screen for the first input test.

## Validation scope

Automatic logs are saved in `%LOCALAPPDATA%\Krasis\diagnostics`. If a problem occurs, check `agent.jsonl`,
`control.jsonl`, and each `*.previous.jsonl`. Key input and tokens are not recorded. Each file has a
maximum of 256KiB, and only one previous file per role is maintained. The PIN is also not recorded in the
log. If the GUI indicates that the log cannot be saved, the history may be incomplete. The generation 1
agent is replaced when the connection is disconnected and refreshed in the new GUI.

The build phase checks the Windows x64 PE format and the end of CLI usage without arguments. Agent/native
input/pairing is not automatically executed. Input transmission, input release, administrator app, secure
desktop, and sleep recovery from the physical device are subject to separate manual verification.
