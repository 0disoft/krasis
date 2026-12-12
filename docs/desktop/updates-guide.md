# Windows and Ubuntu updates

Krasis has separate preview update channels. Use the same channel as your current installation. A software update does not create a new device pairing.

| System | Preview channel | What to expect |
| --- | --- | --- |
| Windows 11 x64 | [Windows Wi-Fi preview releases](https://github.com/0disoft/krasis/releases) | The preview workspace checks a signed update feed. The first installation comes from the Windows ZIP. |
| Ubuntu amd64 | [Signed Ubuntu APT preview](https://github.com/0disoft/krasis/releases/tag/ubuntu-preview-apt) | APT verifies packages against the dedicated archive signing key. The system's existing update schedule determines when an automatic installation runs. |

Use the **Device updates** panel to check the versions reported by both running agents. The Ubuntu package can be installed before the workspace and agent retire, so the version on disk can be newer than the running version for a short time. With idle-aware versions on both devices, Krasis can briefly pause a connected session after both desktops are idle for a minute, activate updates from the configured release channels, and reconnect to the saved pairing. Older builds and unsupported desktops wait for the connection to end or for an explicit update request. If your desktop shows a permission prompt after restarting, approve it for the existing pairing rather than creating a new PIN.

Ubuntu does not receive its packages through the Windows peer transfer controls. A Windows peer does not need to enable inbound updates on Ubuntu. The Ubuntu device gets its update through APT.

For maintainers, build against the exact committed release source and use the existing signed preview workflow or APT publisher for the respective channel. Keep public release titles, notes, and user instructions in English. The [update contract](auto-update.md) records the engineering details.

## Reading Device updates (g623 and later)

Compare the installed copy, running app, running agent and automatic channel side by side. A newer installed copy can be waiting for a restart. A GitHub release may be for manual installation only. The automatic channel shows the last signed Windows offer or the Ubuntu preview version visible in local package metadata. These can lag behind GitHub. A dash means no observation is available, including when a peer is offline or running an older version.

During a safe update pause, check the local status for recent input, file activity or a wait for the other PC. Leave both desktops idle for a minute and let transfers finish. Ubuntu can also ask for system authorization. Approve the prompt on Ubuntu. After restart, check the running generations and reconnection status before assuming the update completed.
