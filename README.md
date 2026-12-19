# Krasis

Krasis shares a mouse and keyboard between two paired computers. Move across the configured screen edge to control the other computer, then cross back to return. Clipboard sharing is optional and can be turned off without disconnecting input.

Krasis is in preview. The current desktop app supports Windows 11 and Ubuntu Wayland. A separate X11 backend is available for development and testing.

## Install the preview

- **Windows 11 (x64)**. Download the latest Windows Wi-Fi preview ZIP from [GitHub Releases](https://github.com/0disoft/krasis/releases). Extract the entire ZIP to one folder and open `krasis.exe`. Keep the other files beside it. The Windows preview uses a signed update feed.
- **Ubuntu Wayland (amd64)**. Install the latest `krasis-workspace` package from the [signed Ubuntu APT preview](https://github.com/0disoft/krasis/releases/tag/ubuntu-preview-apt), then open Krasis from the app launcher. The package registers a signed APT source for future updates. See the [Linux guide](docs/linux.md) for installation, desktop permissions, and building from source.

On one computer, create a pairing PIN. On the other, find the nearby computer and enter the PIN shown on the first screen. Choose which computer sits on the left or right. Ubuntu may ask you to approve input capture, remote input, or clipboard access. Those approvals are separate from pairing. Clipboard sharing must be enabled on both computers.


### Clipboard shelf

Open **Clipboard shelf** in the app or its tray menu on Ubuntu or Windows. Search by name or text, use **↓** to browse the results, and press **Enter** to copy. Mark items as favorites to put them first or show them by themselves. Under **Save a new item**, paste text or a PNG, or choose a PNG file, and select **Save to shelf**. **Copy as plain text** copies the draft without saving it. The shelf works on a single PC without pairing. It keeps up to 100 manually saved items, using a 16 MiB payload budget. Individual items support up to 64 KiB of text or an 8 MiB PNG with at most 8,388,608 pixels.

In g643, expand **Recent clipboard** and choose **Record text this session** to keep up to 30 recent copies in memory on this PC. Recording starts off each time the app launches. Images require a second opt-in. Copies can contain passwords. Choose one hour, 24 hours or until quit. Changing a recording setting clears the list. Closing the window to the tray keeps the session running. Select **Save to shelf** to keep an item after quitting.

Recent history is independent of live clipboard sharing. Turning recording off leaves any existing live sharing in place. Wayland may deliver clipboard changes only when the window regains focus. Fast successive copies can be missed.

**Copy** keeps the item on this PC. Starting with g622, **Share → Send once** queues one saved text or PNG item for the named clipboard peer. Both PCs must have clipboard sharing enabled. Sharing does not replace your local clipboard or enable automatic shelf synchronization.

Ordinary shelf copies stay on the local clipboard. On Ubuntu, the g599 or newer agent also skips desktop clipboard replays matching either of the last two shelf copies. These matches are checked by content, so a regular copy of the same text or PNG can also be skipped. To send the saved item explicitly, choose **Send again** after copying it in the shelf, check the recipient and confirm **Send once**.

### Send a file to a paired PC

On Ubuntu or Windows g600 or later, open **File transfer**, choose a paired device, and select a file of up to 64 MiB. When both agents support g626 large batches, you can select up to 50 files of up to 1 GiB each or review a folder before sending. Clipboard limits are independent. On the receiving PC, open **File transfer** and choose **Accept and choose folder**. Krasis creates a private **Krasis Received** folder in that location. The sending PC shows when the receiver confirms the save. You can keep using another paired PC for mouse, keyboard, and clipboard sharing during the transfer.

On a g644 sender, open **File transfer → Send to multiple devices** when at least two paired devices are available. Select two to four recipients and choose the files once. Each recipient approves its own transfer in turn. The queue shows a separate result for each device. To retry a failed or expired file, reselect it on that device’s row. Completed deliveries are preserved. Send folders to one device at a time.

### Resume an interrupted file transfer

When both PCs run g602 or later, an accepted transfer can resume from its last verified chunk after a temporary network interruption or agent restart, within a 15-minute window for regular small files. Folder members and files over 64 MiB have a 24-hour checkpoint window from their offer. See [transfer limits and recovery](docs/product/02-spec.md). **File transfer** shows how much the receiver has verified. The file is visible in the selected folder once its full hash matches. Krasis delays automatic app replacement while it has a file transfer in progress.

### Organize paired PCs and review received files

Choose a paired PC directly from the connection or file destination list. Open **Device list → Organize devices** for optional local groups and workspaces. The device list shows which PC has the active input connection and when each other PC was last seen. **File transfer → Received files** keeps the latest 30 incoming results across restarts and shows the save location for completed files.

## What the preview supports

| Platform or feature | Scope |
| --- | --- |
| Windows to Windows | Keyboard and pointer sharing, with optional text, image, file, and folder clipboard sharing. |
| Ubuntu Wayland and Windows 11 | Keyboard and pointer handoff in both directions when authorized. Optional text and image clipboard sharing. Desktop permissions and permission restoration depend on the installed portal. |
| Linux X11 | Development backend with keyboard, pointer, text, and PNG clipboard sharing. See the Linux guide for requirements and limits. |
| Screen layout | One active display per computer, with left/right handoff. The development-only above/below preview is [off by default](docs/desktop/product-control.md#preview-an-abovebelow-arrangement). The input connection is limited to two computers at a time. |
| Protected Windows input | Separate Windows-only installation path. Pre-login input is experimental. |

### Display language

On Windows and Linux, open **More → Settings → Language** to select English, Korean, Simplified Chinese, Hindi, Spanish, or French. The desktop app remembers the choice on this computer and updates the tray menu without a restart. Before you choose a language, Krasis uses the first supported language in the webview’s preferences and falls back to English.

## Changes under review after g634

These controls require the corresponding desktop and agent from the preview branch.

- If discovery fails, the workspace distinguishes an unavailable search from no matching
  PC. See [address recovery](docs/desktop/address-recovery.md) before editing a connection.
- To restrict automatic clipboard sharing, turn it off and choose a scope when enabling it.
  Text until agent restart leaves no saved grant. Saved choices include text only, text
  with images, and all supported formats. Only one peer can be selected at a time.
  Ctrl+Shift+Y opens the shelf while the workspace has focus outside an editor or dialog.
- File transfer estimates use newly verified bytes. A disconnected resumable job can
  show the remaining local resume window. It can expire while the other PC is offline.
- On a single-display Windows host with three paired PCs, disconnect input and open
  **Device list** to configure experimental switching. Choose a distinct edge for each
  PC. Return to the host before crossing to another PC. Turn off the preview before
  editing the layout or rolling back. Multi-monitor switching stays separately gated.

In g646, other paired devices appear below the two screens. Use a card to switch input, send files or choose a clipboard shelf item. Check the recipient before sending. After switching, select **Switch back** to return. If the target is unreachable and cleanup finishes, the desktop tries the previous online device once. Use **Device list → Device details** to check compatibility.

In g645, disconnect input and turn off automatic edge switching before editing. In **Device list**, use **Add to layout** on a paired device. Drag it to a free edge or select the device and then the edge. Review the local exit and expected peer entry ranges before applying the move. Set the matching entry on the other computer. No group is required.

**Diagnostics → Check v1 migration** compares saved routes without changing input ownership. The counts describe simulated crossings. They cannot confirm that the other computer is reachable or configured correctly.

## Development

The Go resident agent owns input, networking, pairing, and recovery. The Wails/Svelte desktop app and the CLI use the same authenticated local API. See [Architecture](ARCHITECTURE.md), [Development](DEVELOPMENT.md), and the [documentation index](docs/README.md).

Preview checks do not replace physical-device testing for suspend, screen lock, login transitions, high-polling-rate mice, or interactions with security software. See the [product specification](docs/product/02-spec.md) and [risk register](docs/product/03-risk-register.md) for support and validation boundaries.

### Desktop reliability changes under review

- In **Device list**, expand a listening peer’s details on the connecting PC to
  [save its optional .local name](docs/desktop/address-recovery.md#optional-local-name-on-the-connecting-pc).
- **Device list → Organize devices → Workspace backup and restore** saves one
  profile snapshot on this PC. Check it before restoring. Pairings stay separate.
- **Send next** moves a waiting file to the front of the pending queue.
- Clipboard consent shows the previous persistent choice for the selected PC.
  The choice is informational. The shelf can also filter all text items.
