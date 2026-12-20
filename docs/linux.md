# Krasis on Linux

Krasis offers an Ubuntu Wayland preview and a separate development backend for X11. Use one active display per computer and a left/right layout. Linux uses the same paired-device trust and input leases as Windows, but does not install the Windows protected-input service.

## Install on Ubuntu Wayland

1. Download the newest amd64 `krasis-workspace` package from the [Ubuntu APT preview release](https://github.com/0disoft/krasis/releases/tag/ubuntu-preview-apt).
2. Open the downloaded package with your package installer, or run `sudo apt install ./<downloaded-package>.deb` from its folder.
3. Open **Krasis** from the applications menu. The desktop and tray use the same Wails/Svelte workspace as Windows. Closing its window leaves the tray running. Quitting the management app does not stop the resident agent.
4. On Windows 11, extract the entire [Windows Wi-Fi preview ZIP](https://github.com/0disoft/krasis/releases) to one folder and open `krasis.exe`. If an older agent is already running from another folder, close it before starting the new workspace.

Ubuntu upgrades reuse existing device pairings and user data. The package registers a dedicated, signed APT source and an allowed unattended-upgrades origin. Ubuntu decides when to install automatic updates. The workspace checks for a newly installed binary and can restart after the active connection is safe to retire. The **Device updates** panel reports running versions, not only the versions installed on disk. Windows and Ubuntu use separate update channels. See [Windows and Ubuntu updates](desktop/updates-guide.md).

## Pair and connect

On one computer, create a pairing PIN. On the other, select the nearby device and enter the six-digit PIN within two minutes. Discovery requires the same network, peer-to-peer communication, and local UDP broadcast. Once paired, choose the saved device instead of creating another PIN.

For Ubuntu on the left and Windows on the right, move the Ubuntu pointer across its right edge. To return, move across the Windows left edge. To initiate a new handoff from Windows using its own touchpad or keyboard, allow the Windows peer to control Ubuntu in the saved device's input settings and approve Ubuntu's remote keyboard and pointer request. Keyboard input follows the pointer. If another sharing app owns the same screen edge, disconnect it before testing Krasis.

Ubuntu may show separate prompts for input capture, remote keyboard and pointer access, and clipboard sharing. None of these approvals re-pairs the device. Declining incoming control does not cancel an independently approved outgoing input session. If an input approval times out, use **Request permission again** for the existing device. No agent restart is needed. A brief network reconnect can reuse an active portal session. Changing the display layout or revoking permission ends the affected session. New handoffs are disabled in the screen corners, but an already forwarded pointer can return across the boundary.

Starting with g619, the packaged Ubuntu workspace distinguishes a down network link from a terminal input fault. Network retries stay with the running agent. After a previously connected input session faults, the workspace attempts to save local diagnostics and can replace the agent up to three times for the saved connection. It checks desktop readiness, transfer activity and the trusted device identity before resuming. A brief reconnection does not renew the retry budget.

Starting with g638, a package upgrade can keep an approved Wayland input capture session paused for up to 20 seconds while the agent restarts. A running g651 or later agent can also do this during a clean maintenance restart of the same installed version. This requires one display, one active edge, the same saved peer and capture layout, and an unchanged capture helper. Only automatic resume can reuse it. Upgrading from an older agent, losing the portal session or changing the helper can require approval again. A manual disconnect, screen lock, forced exit or crash does not use this handoff. If the portal session ends, Ubuntu may ask again. Remote input and clipboard permissions are separate.

If **Recovery needed** persists, open **Diagnostics** or choose **Recover agent**, then reconnect to the saved device. A manual disconnect or an expired permission prompt requires an explicit action.

## Share the clipboard

Enable clipboard sharing for the paired device on both computers, then approve the separate clipboard request on Ubuntu. Newly copied text and images can be shared. Existing clipboard content is not sent simply because sharing was enabled. Linux desktop builds do not share files or folders through the clipboard.

The workspace shows clipboard access for each computer under the sharing controls. If Ubuntu loses the clipboard session, Krasis attempts to recover it. If approval times out or was not granted, select **Request clipboard permission again** on Ubuntu and respond to the desktop prompt. The existing peer selection and input connection stay in place. A peer that supplies no recent access status appears as **Clipboard status unavailable**. **Clipboard access ready** describes the bridge. **Image ready to paste on this PC** describes the most recent image applied here.

Starting with g598, a recent receipt for a large or slow image can appear even when the app did not poll during the transfer. The image notice expires after five seconds. A fresh local copy or loss of the Ubuntu clipboard session clears the superseded local paste-readiness receipt. See the [clipboard acceptance procedure](validation/clipboard-acceptance.md) for testing the first paste and input response on a paired Windows and Ubuntu desktop.

With g622 on both PCs, a large or slow image transfer can show **Image received by peer** and then **Image ready to paste on the other PC**. The sender only shows the latter after a matching native clipboard acknowledgment. Older peers or missing receipts leave remote readiness unconfirmed. Fast small copies remain quiet.

The shelf’s **Copy** action is local. Ubuntu may re-offer a selection without its private marker. Krasis checks ownership and selection changes, then withholds ambiguous matches with either of the two most recent shelf copies. To send the same content deliberately, choose **Share**, verify the clipboard peer and select **Send once**. This queues the saved item without changing the replay filter.

The Ubuntu receiver can read PNG or supported Windows DIB clipboard images. A portal can advertise an image before a receiving application asks for its bytes. A transfer marked applied is not proof that a particular application can insert the image. Use an image-capable editor to check a paste.

Permission restoration is conditional. When the desktop portal grants a persistent clipboard-only permission, Krasis stores the opaque restore token in the user's private data directory and uses the replacement token returned by the portal. If the portal does not return a token, rejects it, or has had its permission revoked, approve the desktop prompt again. Clipboard sharing does not request screen sharing or remote input. The Krasis package does not patch the system portal. Input capture restoration likewise depends on the portal and libportal version.

On g587, a temporarily unavailable lock check blocks input while the user-session agent keeps running and waits for monitoring to recover. A confirmed screen lock, suspend, or logout still follows the normal input shutdown path.

## Build or use the CLI

To build a Wayland bundle, install a C compiler, pkg-config, and the libportal, libei, and GLib/GIO development packages. Building the Ubuntu workspace package also requires GTK 4 and WebKitGTK 6.0 development files.

```sh
sh scripts/build-linux.sh --wayland
sh scripts/build-linux-deb.sh
```

For X11, the runtime requires the Go toolchain specified by the module, Linux 5.6 or later for `openat2`, systemd-logind, an authenticated local X11 session, XTEST, XFIXES 4 or later, XKB, and one active output. Supported display dimensions are 3 to 32767 pixels on each axis. The agent runs as the signed-in user and uses the user's `DISPLAY` and `XAUTHORITY`. It does not need root, `/dev/input`, or `/dev/uinput`. Do not disable X11 access control with `xhost +`.

```sh
sh scripts/build-linux.sh
cd dist/linux/$(go env GOARCH)
./krasis-cli start
./krasis-cli --json doctor
```

Keep the bundled executables together. The CLI can start the same user agent when pairing or connecting. Data lives in `$XDG_DATA_HOME/Krasis`, or `$HOME/.local/share/Krasis` when XDG_DATA_HOME is unset. One resident agent is allowed per user. Changing HOME does not create a second instance for the same UID.

After pairing, set the peer address and the edge that pointer input exits **on the current computer**. A computer on the right exits to the left. See the [CLI contract](cli/command-contract.md) for PIN pairing and input consent.

```sh
./krasis-cli connection set OTHER OTHER_IP:PORT LEFT
./krasis-cli connect OTHER
./krasis-cli clipboard on OTHER
```

Use `disconnect` to end the connection and `safe-stop` to stop the agent. Ctrl+Alt+Shift+F12 requests an emergency return and releases remote held input. The Linux agent starts its X11 clipboard bridge automatically. The standalone `krasis-clipboard` diagnostic must not run alongside that bridge on the same display.

## Optional reconnect after login

On Ubuntu, the open workspace or tray can restore a saved connection after unlock or resume. The system may ask for fresh Wayland permission if the permission session ended.

On X11, the optional session watcher restores the agent and a saved connection after unlock or resume. Pair, configure the peer, and connect successfully before enabling the watcher:

```sh
./krasis-cli watch
```

For desktop startup, point your autostart entry to the installed CLI beside its matching agent, for example:

```ini
[Desktop Entry]
Type=Application
Name=Krasis session watch
Exec=/absolute/install/path/krasis-cli watch
Terminal=false
```

The watcher only works after a graphical login. It requires logind to confirm that the current user's session is active and unlocked. A screensaver reporting active is treated as a lock, and missing or failed session checks are not treated as safe. It does not override a manual disconnect, safe stop, trust revocation, or a mismatch between the saved peer and its current fingerprint.

A confirmed X11 session lock immediately blocks input and stops the agent after it releases held input. A temporary failure to verify the desktop lock state also blocks input, but the agent stays running and waits for fresh safety checks. These are distinct from each other and from a failed input cleanup.

## Verification and limits

- Physical tests on paired Ubuntu Wayland and Windows 11 laptops covered pointer handoff and return, and image clipboard delivery. The g587 Wayland fix was verified with an image-capable GTK editor after the image arrived from Windows.
- The [Debian desktop VM record](validation/linux-desktop-vm-2026-11-11.md) documents graphical locking, suspend, reboot, and X11 reconnection. It does not establish equivalent behavior on physical hardware or Wayland.
- Linux CI compiles the bundle, tests the packages, and runs `go vet`. The X11 harness uses two isolated Xvfb servers. A separate lifecycle run uses dedicated PAM/logind users and checks cleanup of held input and reconnection. It does not reproduce every window manager or device configuration.

Run the native X11 smoke checks only against dedicated test displays. They can move the pointer and send keystrokes:

```sh
bash scripts/test-linux-x11.sh

DISPLAY=:91 KRASIS_X11_TEST=1 go test -race -count=1 ./internal/x11desktop ./internal/wininput
DISPLAY=:91 KRASIS_X11_TEST=1 go test -count=1 -timeout=3m ./internal/residentagent -run '^TestLinuxX11CLIInteroperability$' -v
```

To run the logind lifecycle checks, provide two dedicated local users, a test PAM service, and the privileges and X11 tools required by the harness. Do not substitute regular user accounts:

```sh
KRASIS_X11_ACTUAL_LIFECYCLE=1 \
KRASIS_X11_TEST_LOCAL_USER=DEDICATED_A \
KRASIS_X11_TEST_PEER_USER=DEDICATED_B \
KRASIS_X11_TEST_PAM_SERVICE=krasis-ci \
bash scripts/test-linux-x11.sh
```

`KRASIS_X11_TEST_SCOPE=logind` selects only the session checks. The X11 harness does not replace tests for a physical computer's popup, lock, suspend, or power-loss behavior.
