# Product specification

- Status: Draft
- Owner: cherr
- Decisions: [ADR 0001](../adr/0001-initial-architecture-boundaries.md), [ADR 0002](../adr/0002-contract-source-of-truth.md)

## MVP scope

- Two Windows laptops owned by the same user, with one active display on each.
- Side-by-side layout and screen-edge handoff in both directions.
- Forwarding of keys, pointer movement, wheel input, and basic mouse buttons.
- Device pairing, mutual authentication, and reconnection on a local network.
- A tray app for checking and configuring connection state, peers, layout, and safety.
- CLI status, diagnostics, pairing, and disconnect commands.
- Text, image, file, and folder clipboard sharing with a selected peer when explicitly enabled.
- Optional Protected Input installation and development build updates from an approved peer.
- Windows launch at sign-in and recovery after agent exit, enabled by default.
- Per-user application installation, Start menu and app list integration, repair, and removal that preserves settings.
- Install and repair first copy and verify the new files. They then safely stop the running app and connection, open the new app, and resume a saved connection. If file preparation fails, leave the running app alone. If shutdown cannot be verified, stop the installation. Preserve manual disconnect intent.
- The no-devices view explains networking, PIN enrollment, and screen-edge handoff, and offers access to existing enrollment screens.
- Builds with the release public key can automatically update from signed GitHub release metadata.

Linux development builds share mouse, touchpad, and keyboard input bidirectionally between Ubuntu Wayland and an ordinary Windows 11 user session. Receiving input on Ubuntu requires permission for the existing paired device and approval of the OS keyboard and pointer prompt. Moving to one screen edge enters the peer display. Moving to the peer's return edge brings input back. Text and PNG clipboard sharing requires selecting the devices on both sides and approving it in the portal.

If the Wayland clipboard portal loses an active session, Krasis opens a replacement clipboard session for the same selected peer and uses any approval the desktop can restore. If the desktop requires fresh approval, it shows its normal prompt. Starting with g597, the workspace displays clipboard access separately from consent and input connection, including recovery, approval waiting, and approval timeout. A cancelled, denied, or expired prompt stops automatic recovery. The user can request clipboard permission again on Ubuntu while keeping the existing peer selection and input connection.

An image still in progress may show a clipboard notice in the workspace. The sending workspace reports transfer completion, not whether the other desktop has applied it. The receiving workspace reports paste readiness only after native clipboard installation. Neither status certifies a paste into another app. g597 can reuse the received pixel buffer when preparing a 32-bit Windows bitmap for Linux. The clipboard protocol, limits, and approvals are unchanged.

Starting with g598, the desktop may display a fresh completion for a large or slow image observed between polls. A versioned local status read supplies relative stage timings. The peer protocol, v1 local response, approval rules, and update outcome remain compatible. This observation contains no clipboard data, paths, or transfer identifiers.

g594 lets users place the other device above or below from Screen arrangement on each app, without restarting either agent. Both devices must choose complementary edges. Existing side-by-side layouts and g593 preview files are not activated as vertical layouts by updating. It is limited to two computers with one active display each, using a Windows user session or GNOME Wayland. A peer with a different arrangement or older input protocol cannot enter a vertical input session. Standard left/right handoff remains the supported default.

g596 adds opt-in **Shared edge segment (Preview)** under Screen arrangement for one display per device on Windows and GNOME Wayland. Set one percentage range per physical display. The range runs top to bottom for left/right placement and left to right for above/below placement. Both devices must select opposite edges and the same ranges with their local and remote roles reversed. Pointer crossings outside the agreed segment remain on the current display. Inside it, entry and return preserve relative position within the segment. The ordinary release and emergency controls still work independently of edge location.

The input session must negotiate the exact complementary profile using the existing authenticated transport. A recent authenticated peer profile lets the UI distinguish a direction mismatch from a range mismatch. While disconnected, the user can confirm the complementary position and load the peer's ranges as a draft, then explicitly save the ranges on this device. These hints never authorize a lease or change the peer's settings. There is no fallback to a full-edge session while one side has selected a segment. To return to the old behavior, disconnect and choose **Use full edge** on each device that saved a segment. Unconfigured and legacy full-edge settings are unchanged, and activating the preview never changes pairing data or OS permission.

## Outside the MVP

- General multi-device input control and multi-monitor input topologies.
- Screen sharing, audio sharing, and continuous file synchronization.
- Internet relays, cloud accounts, and telemetry.
- Login screens and the Windows secure desktop.
- Guaranteed input to elevated apps or Windows PIN dialogs through the portable input path.
- Wayland file and folder clipboard sharing and non-Windows operating systems other than Linux. See [Linux support](../linux.md) for development backends.

## File transfer between paired PCs

g600 adds **File transfer** to the Ubuntu and Windows workspaces. Choose a paired destination and one regular file up to 64 MiB. The other PC shows the sending device, file name and size. The receiver can decline or accept and choose where to create the private **Krasis Received** folder. An active input session or clipboard selection can continue independently of the chosen destination.

The existing authenticated management connection advertises a file transfer capability. A shared management listener can serve several paired peers on the same address, using each peer's pinned product key and current trust. A file offer and its acceptance belong to one peer and one transfer ID. Only the intended recipient can fetch the bytes and only an explicitly accepted upload can write a temporary file. The receiver checks the size and SHA-256 before committing the file without replacing any existing file. The sender reports a successful save after the receiver confirms it.

Both devices need g600 or later for this operation. Each PC can send and receive one file at a time. The g600–g601 protocol keeps jobs in memory and expires offers after four minutes. Failed transfers can be offered again manually.

## Device groups and received-file history

g601 adds **Device list** to both desktop apps. Group assignments are stored locally by paired certificate fingerprint. Clearing the group name removes the assignment. Group labels appear only inside **Organize devices** and have no effect on pairing, input routing, or permissions.

The device list distinguishes the active input connection from a recent authenticated management status. An older observation is shown as a last-seen time. Older peers without a status observation show unknown presence. A destination still needs fresh file support, current trust, and receiver acceptance.

The receiving agent keeps the latest 100 terminal results (30 before g626) on this PC, including completed, declined, canceled, expired, and failed transfers. Only completed entries record a save location. Use **Open folder** on a completed entry to open its saved folder in the system file manager. The history contains file names, byte counts, the peer fingerprint, and finish time, and is never sent to peers. If the local store cannot be loaded or saved, the app reports incomplete history, and the usual transfer result still applies. A g600 peer can still send and receive through the original protocol.

## Workspace profiles and LAN recovery

The default device list and the connection and file selectors show paired devices directly. Open **Device list → Organize devices** to select a saved workspace or **All devices**. Empty legacy slots remain hidden unless active. Each named profile keeps one default input device and one default file destination on the current PC. The defaults apply when input is local and when opening a new file send. You can still choose any eligible paired device. Switching profiles leaves an active input session, clipboard grant, and queued or active transfers with their current peers. **All devices** has no profile defaults.

### Custom workspaces (g624)

Open **Device list → Organize devices → Add workspace**. Select paired devices and optionally give them local labels. Pick separate input and file defaults from those members. Labels appear alongside the paired name in the directory and selectors. Identity, trust and permissions stay with the original fingerprint. A device can belong to multiple workspaces. Existing groups remain independent. Editing a workspace does not change an active connection or redirect a transfer. Deleting the active custom workspace returns to **All devices**. The two legacy profiles can be edited but cannot be deleted.

A suggestion appears only when one other workspace has a unique highest positive count of online members observed by the authenticated management channel. Ties and stale observations do not trigger a switch. Select the suggestion to apply it. The recommendation does not use Wi-Fi names or grant input permissions.

The directory shows the last management observation available to the running agent. Expand **Device details** to inspect the running agent generation, input connection, local clipboard sharing selection and advertised capabilities. An offline indication means a previous management observation has expired. Missing information remains unknown. A clipboard selection or advertised file capability does not guarantee successful delivery.

The desktop reads the previous workspace-profiles.json when no v2 document exists. Legacy profiles retain their defaults and those devices become initial members. The first successful preference change writes workspace-profiles-v2.json separately. Older versions still see their original settings. Edits are not synchronized between formats. Each PC supports up to 16 custom workspaces, 64 members per workspace, 48 characters per label and a 64 KiB total document budget.

### LAN recovery

Starting with g674, a connected workspace can show input delay or input recovery
while the transport remains connected. Reconnecting takes precedence when the
transport is lost. The existing workspace and screen placement remain selected.
After verified release, control stays local until the next authorized crossing.
The recovery target is P95 within two seconds from peer availability in the
tested LAN scenarios. Unverified cleanup, permissions and trust failures still
block automatic control.

If the saved private IPv4 management endpoint becomes unreachable, g612 can discover a paired listener on the same subnet. A LAN reply includes only the requested port and a reply nonce. Before using the new address, the existing management client checks the paired key and role with mutual TLS, a valid status response, and current trust. The recovered route is held in memory. File jobs retain their original peer, ID and verified checkpoint. With an older listener, the saved endpoint continues to work as before. Discovery requires UDP 45875 and device-to-device traffic on the same subnet. If a private address changes while the agent is running, the listener may follow its original interface when that interface has a unique private IPv4 address. After the agent starts with a stale bind and cannot identify the original interface, restore the listener address locally.

## Restartable file transfers

When both paired agents support the g602 file capability, they use an independent chunk request lane. The receiving agent verifies each 1 MiB chunk, saves its contiguous offset after syncing the partial file, and checks the full original SHA-256 before promoting it without overwriting a destination file. The sender spools the selected file locally so a restarted agent can resume the same data. A transfer may resume for up to 15 minutes from the time it was offered, provided the devices remain paired and the original save folder is accessible. A final receipt can be replayed for the same peer and transfer ID without saving another copy. g600 and g601 peers continue to use the original protocol.

Only one chunk is in flight per direction per agent. The default pacing rate is 4 MiB/s per direction. File data and file control use separate HTTP lanes so status, clipboard, and the input transport stay independent. Windows release replacement, Ubuntu agent replacement following APT installation, and peer-update claims defer during local file preparation, a user-initiated send, or an accepted receive. Unaccepted incoming offers do not block maintenance. On Ubuntu, installing package files to disk remains managed by APT.

Both agents must support g604 adaptive pacing before a connector may use the faster 8 MiB/s ceiling. Each desktop must report fresh idle evidence with no active remote input lease. Three consecutive file-control replies must arrive within 40 ms each. Active input, uncertain idle evidence, slow replies, or a failed exchange returns the transfer to the 4 MiB/s rate. This affects only new chunks. The receiver continues to use authenticated 1 MiB checkpoints and the final SHA-256 check. Older paired versions continue at their existing rate.

The file dialog keeps the last verified byte count visible while waiting for a paired device to reconnect or resuming from a checkpoint. The local progress response adds an optional `link` state for those phases. A live connection alone does not advance the byte count.

## File send queue

Starting with g605, the Ubuntu and Windows file pickers can select up to 12 files for one paired destination. The sending agent offers one file at a time in picker order. The original queue limits are 12 files and 64 MiB per file. See the extended limits below for g626. Without batch support on both sides, each file requires separate acceptance. Resumable transfers spool only the current file and keep the existing checkpoint and hash checks.

The send queue shows each file's outcome and keeps waiting entries when the window closes or the agent restarts. Pending entries can be removed locally. **Pause after current file** keeps the remaining entries queued, even across an app update. **Resume sending** starts the next offer once the peer is reachable. A new offer waits while an update holds the file maintenance fence.

The agent stores the ordered list, local source metadata, and pause state in a protected local file. Before preparing an offer it rechecks the destination and the selected file's identity, size, and modification time. Source paths are removed from the queue record as items leave the waiting state. A restored active item must have its original send checkpoint. If that checkpoint is missing, the app reports the interrupted item without automatically offering it again. Separate local queue commands expose these controls. The existing file status commands and peer messages keep their original format. Earlier agents can still send single files.

### Sequential delivery to multiple devices (g644)

Select two to four distinct paired recipients before opening the native file picker. The sender inspects each file once at selection and checks the selected source again before sending. Each recipient has its own queue ID, file IDs, approval, and outcomes. The sender publishes offers to one recipient at a time. A declined batch affects only that recipient. Each recipient uses its negotiated batch or per-file review flow.

The selection limit is 50 files when all recipients support large batches, otherwise 12. The per-file limit is 1 GiB for large transfers and 64 MiB for legacy recipients. An oversized legacy item can fail on that device while a capable device still receives it. Folder review remains single-recipient.

Pause applies to the plan after the active file. Removing a pending item affects only its recipient. Before an offer is published, 30 seconds of missing eligibility marks that recipient’s remaining pending files as failed. Active transfers retain the existing restart and resume deadlines. A retry requires reselecting a failed or expired file for that recipient. Terminal records retain no source path.

Single-recipient queues and transfer checkpoints keep their existing formats. Multi-recipient queues add an optional `others` array to the private queue record. Only the current destination can own an active checkpoint. A pre-g644 sender cannot read this extended record. Before downgrading, finish the plan and replace it with a single-recipient queue.

### Adaptive file pacing (g644)

A completed local boundary-to-grant measurement of at least 80 ms temporarily withdraws file acceleration for ten seconds. Receiver wait time does not affect this decision. After a slow link, rollback, stall or low verified throughput, the connector waits three quiet seconds before counting healthy replies again. Existing negotiated speed ceilings remain in effect. The desktop smooths estimates using verified byte advances and includes time spent waiting between them. A new job, rewind, reconnect or long observation gap resets the estimate.

## Batch file acceptance

When both paired agents support g611 batch acceptance, the receiver can review the sender, file names and sizes, and total size before accepting a group. Choose the destination with the native folder picker. The file dialog shows the resulting **Krasis Received** path before **Accept all** becomes available. Each receiver can review or accept one batch at a time. Single-file sends and older agents continue to ask for permission per file.

The sender freezes an ordered manifest of file IDs, names, sizes, and hashes before offering it. The approved manifest, destination, and position survive a reconnect or agent restart within the 15-minute approval window. The sender spools only the next file, compares its original identity and content with the manifest, and marks changed files as failed. Later unchanged files continue in picker order. Canceling or removing a queued item skips it. Declining or letting a batch expire ends the remaining queue. A file already receiving retains its own checkpoint and deadline.

Batch consent uses a separate negotiated file-control route and protected local state. The existing chunk lane, resume checkpoint, SHA-256 verification, final receipts, and no-overwrite promotion handle each file as before. The original queue record and legacy control and status formats remain readable. Batch metadata carries no local paths.

## Extended file transfers (g626)

Both agents must advertise resumable batch transfers and the g626 large-file capability. **File transfer** then supports up to 50 files of up to 1 GiB each. The local request size is still bounded, so long paths may require smaller selections. Older peers use the original limits. Clipboard sharing retains its separate limits.

Use **Choose folder** to review paths, sizes and the total before sending. Only regular files are included. Empty directories are omitted. A scan accepts up to 512 entries and 16 directory levels including the selected folder. Links, unsafe names and conflicting relative paths are rejected. The receiver reviews the manifest and chooses a parent folder. Krasis creates a private directory inside **Krasis Received**. If the top-level name exists, choose another location or save a separate copy with a generated name. Existing files are never overwritten. Use **Open folder** in history to access a completed file's directory.

The sender hashes files sequentially and spools the active file. Free space checks for large spools and extended receipts include a 16 MiB margin. They do not reserve space against other applications. The initial batch review expires after 15 minutes. Once accepted, an extended batch is authorized for up to 24 hours. Each folder member and each file larger than 64 MiB has its own 24-hour checkpoint deadline from its offer. Ordinary smaller files retain their 15-minute deadline. Reopening the agents resumes verified chunks while the saved source, destination, pairing and checkpoints remain usable. To retry a finished folder queue, select the same destination and reselect the original folder. Only failed and expired paths are reviewed for a new offer and new receiver consent.

The connector schedules the next 1 MiB chunk after 500 ms when input is active or idle evidence is missing. Idle peers can use 125 ms after three healthy replies. Control latency above 150 ms or a second without verified progress backs off to one second. These intervals are scheduling targets, not guaranteed throughput.

## Switching input devices

Starting with g606, open **Devices** and choose **Switch to this device** next to a paired PC. The local agent checks the selected identity and its saved placement, releases the old keyboard and pointer session, then checks the target again before starting the existing input connection. Only one peer owns an input session at a time. File transfers continue with their original recipients during the switch.

If the target cannot be reached, network acquisition ends after 30 seconds. The existing local permission prompt has its own deadline, and a reported remote permission prompt can extend the wait up to five minutes from the start of acquisition. The app shows that input remains available on the local PC after a timeout. Login and background recovery save the new peer once a connection is established. The agent leaves input local after a failed switch. The g646 desktop can then request a fresh connection as described below. If the old input session fails to release, the app retains its existing recovery requirement.

The existing pairing, per-device layout, and input protocol apply to each connection. Only the initiating PC needs the g606 switch operation. A desktop app paired with an older local agent keeps the regular connect and disconnect controls.

## Three-device edge switching

A Windows or GNOME Wayland PC with one active display can assign two paired devices to different saved screen edges. In **Device list → Three-device edge switching**, select both devices and enable edge switching while input sharing is disconnected. Connect to one of those devices to arm the layout. From the base PC's physical mouse, return from the first peer to the base, then push toward the second peer's edge. The base releases the old input session before connecting to the next device. If connection or consent takes time, input stays local. Push toward the same edge again once connected to cross. Switching works in either direction through the base.

The Windows input owner checks foreground and pressed-input admission at the second edge. The Wayland portal has a second barrier that releases capture locally and discards captured input before asking the agent to switch. It suppresses the switch when it observes key, button, or wheel activity during that capture. If GNOME rejects only the second barrier, the original barrier remains in use. Existing session cleanup, trust checks, and permission prompts still apply to the target. When a target cannot connect within the acquisition window, use the device list to reconnect. Paired files, layouts, and the regular connect, disconnect, and manual switch operations remain available. The layout stores only the two selected fingerprints in a separate local preference, and uses the existing peer protocol.

With g609, a Windows base using portable input can continue the same push to a prepared g609 Windows peer. The base uses recent authenticated device status to check that the peer is available and its saved edge and shared segment match. The previous input session still releases first. If the original push ends, the local pointer moves away from the edge, a key or button is used, or the next connection takes too long, move away from the edge and push again after connecting. The second push remains available on Wayland and Windows Protected Input bases, and when the target runs an older agent. The fast path is part of the opt-in layout and does not change pairing or desktop consent.

### Placement editor and admission (g625)

While disconnected, turn edge switching off to edit. Drag either device onto a free edge or select the device and then click the edge. Each move immediately updates that peer's existing placement on this PC, including ordinary two-device connections. The bar shows the local crossing range. Set the opposite edge and matching range on the other PC. Enabling the layout saves the two paired fingerprints. Offline peers can be arranged in advance.

Before releasing a session and again before starting the replacement, the base rechecks the saved layout. When management is available it requires a fresh online observation, no competing input state and a compatible shared range. It checks the opposite edge when advertised and the ready flag on Windows peers advertising an input edge. A refusal before release keeps the original session. After a successful release, a rejected replacement or acquisition timeout leaves input local. A native release failure requires recovery. There is only one input owner.

### Input shortcuts (g625)

In **Device list → Input shortcuts**, assign up to three paired devices to distinct Ctrl+Alt digits from 1 to 9. These optional shortcuts request the same single-session switch as the device list. A switch selects a connection, and the ordinary edge gesture transfers the pointer. Return through the peer's edge before choosing another device. Ctrl+Alt+Home disconnects the input session. Set every assignment to **Unassigned** to remove the shortcuts. They start disabled and do not follow workspace recommendations.

The desktop stores only digits and paired fingerprints in input-shortcuts.json. It uses Wails global shortcut registration while running. Windows may reject a reserved key. Wayland requires the GlobalShortcuts portal and user approval. The compositor may choose different keys. A saved assignment does not confirm that the compositor has delivered a shortcut. Use the device list if the portal is unavailable or the OS does not deliver shortcuts during input capture.

## Device actions (g646)

With at least two paired peers, the desktop shows other devices below the two primary screens. Online cards show assigned shortcuts and open the existing input, file and shelf actions. Offline cards show the last observation when available. A file or shelf action preselects a recipient without changing continuous clipboard sharing, saved profiles, active transfers or input ownership. Sending still requires the usual confirmation.

After an acknowledged desktop switch from a connected peer, the app offers **Switch back** on success. On a matching local timeout or connection failure, it can issue one new switch through the normal admission path after cleanup. This requires the same online fingerprint and alias. Cancellation, permission expiry, uncertain status and failed cleanup do not trigger a return attempt. The app keeps this intent in memory only. Screen-edge and CLI switches retain their existing behavior.

Device details use the current peer report for large transfers. Monitor selection reports the local preview build state only. There is no peer monitor capability in this report.

## Layout review (g645)

While disconnected with automatic edge switching disabled, paired devices can be added directly from the directory. Adding a peer fills an empty draft slot. The existing host limits still apply. The board highlights the crossing segment on the side facing the local screen. Vertical edges measure from the top and horizontal edges from the left. The default range illustrates the two percent corner guard.

A proposed move shows the expected opposite edge and both local and remote ranges. Conflicting assignments are highlighted and block enabling the layout. The desktop rechecks the selected placements, overlap ranges, vertical capability and rearm distances before applying a move or enabling automatic switching. A changed value requires a fresh review. Applying a move updates the local placement only. The peer still needs a compatible configuration.

Diagnostics can compare saved placements with isolated v1 routes. See [Workspace v1 transition](v1-transition.md). The active router, pairing records and monitor release gate are unchanged.

## Dual-monitor development preview

In g628, build both the desktop and agent with the additional
`dual_monitor_preview` tag. While disconnected, open Settings → Screen layout.
Choose the remote edge first, then the local display position. Use Left or Right
for two adjacent screens, Above or Below for a vertical stack. The position
identifies a desktop region, not a hardware serial number. It follows the layout
if devices are swapped. The optional local `monitor-boundaries.json` file stores
one position per edge, shared by all peers on that edge. Selecting Automatic
clears the override. Ordinary builds ignore this preference.

At connection time the agent resolves the position against the current layout,
including negative origins. A shared top or bottom can be assigned to either
side-by-side display, and a shared left or right to either stacked display.
An incompatible position or internal join cannot start dual capture. Disconnect
and select Automatic or use one screen to recover. One active display ignores
the position. Only coordinates normalized to the selected span cross the wire.
Boundary diagnostics report position and, where available, effective DPI.
Unknown physical dimensions on Wayland are recorded as zero.

See [monitor validation](../validation/g628-monitors.md) for the test matrix.


g613 implements a dual-monitor base for development builds compiled with the `dual_monitor_preview` Go build tag. The regular Ubuntu and Windows packages keep the single-monitor requirement pending physical Windows and GNOME validation. The base uses two touching, non-overlapping displays, one paired single-display PC, and one saved exterior edge. If both displays share the furthest coordinate for that edge, automatic selection requires a different edge or an explicit position. A join between two local displays never acts as the remote boundary.

The portable Windows agent uses per-monitor physical rectangles and tracks effective DPI. On GNOME Wayland, the agent selects the exterior boundary from the compositor's capture zones. For inbound control, the absolute EIS devices must provide matching regions with the same relative positions. The preview holds the selected rectangle for the life of the input session. A confirmed topology change retires the old capture or input lease before the desktop requests a fresh connection. Recovery requires the input owner to complete cleanup. The preview keeps the saved pair and the existing normalized edge coordinates. Single-monitor connections and their saved three-device layout continue to use the existing behavior.

## Input switch status and recovery

Starting with g608, the workspace names the selected target and shows when Krasis is releasing the old connection, connecting to the target, waiting for desktop approval here or on the other PC, or releasing input after cancellation or timeout. The app reports a successful switch only after the new supervisor connects. It reports local input only after cleanup completes. If release cannot be confirmed, the app keeps the recovery action available.

The agent owns this status for both manual and screen-edge switching. Local permission events belong to the current runner. Remote permission status is based on a recent authenticated observation for the target. A newly polled copy of an old permission timeout cannot be used as the new attempt's timeout. Prompt controls remain with the desktop that requests permission.

The authenticated workspace status v6 read adds an optional `inputSwitch` object. Earlier status versions, the existing switch command and peer wire format retain their shapes. The ordinary apply gate still rejects an update while a switch owns input or reserves the slot. File transfers keep their original recipients.

## Local clipboard shelf

In g627 the tray and the Shelf button open the same quick actions panel. Organize
saved items by folder, display name and up to eight comma-separated tags. Mark
text as a phrase or code snippet. Filtering and PNG thumbnails work offline.
The private version 1 labels file is independent of the content and favorites.
Older builds show the original names. Thumbnails are generated on demand.

Choose a device to connect input or open Files with that recipient selected.
Disconnect releases the current input connection. The recent folder shortcut
opens the containing directory of the last completed receipt, never the file.

Sharing requires selecting an item and confirming its recipient. The current
clipboard partner uses the existing sharing path. For another online g627+
device, the recipient opens Shelf and accepts a one-time offer to copy the item.
One outgoing offer can be pending per sender. A new offer replaces it, and it
expires after two minutes. The receiver can dismiss it locally. Neither the
input target nor continuous sharing changes. The shelf itself stays local.

Starting with g610, the tray opens the shelf with search focused. Favorites appear first in saved order and can be filtered independently. Press Down to browse matching items and Enter to copy the selected item, or the first match from the search field. The shelf works on one computer without pairing. Saving still requires an explicit action, and copying still uses the local desktop clipboard protection.

A validated in-memory search index retains names, searchable text, and previews. It discards PNG data and is rebuilt when the shelf file changes. The existing version 1 shelf remains the source for copying. Favorite IDs are stored separately in the same private local directory. An unreadable favorites file leaves search and copy available, and older apps can keep reading and editing the original shelf.

### Recent clipboard (g643)

Recording is off at each workspace launch. A user can opt in to text and separately include images. Each setting change or clear starts an empty list. The session ends when the workspace process exits, including during updates. Timed entries also expire after one or 24 hours, whichever configured limit arrives first. The list retains the latest 30 distinct entries within 16 MiB and uses the saved shelf's individual payload limits. A repeat moves to the front with a fresh ID. Old IDs cannot select a replacement.

The native workspace watches new desktop changes independently of pairing. Windows checks clipboard sequence changes at 350 ms intervals. GTK receives compositor notifications, which can be delayed or absent on Wayland. Rapid changes may supersede a pending read. Recognized shelf and remote markers exclude a selection from recording. Third-party clipboard managers may strip markers. The Ubuntu agent keeps the two-copy content fallback for automatic sharing. A saved item's explicit one-time send still requires recipient confirmation in the sender UI.

The collapsed panel requests status only. Opening it requests summaries. Image thumbnails are generated on demand. Copy uses the existing private writer. Delete removes a recent entry. Save moves it to the existing persistent shelf only after a successful write. A recent ID cannot be used as a share action. Live clipboard sharing remains a separate setting. Neither the history nor its consent is written to disk by Krasis.

## Local update history (g640)

Device Updates shows up to 20 local replacement attempts, newest first. Checking for an update and installing it are separate actions. A manual check can lead to an idle installation. Enabling automatic updates triggers an automatic check. A cached Windows package with no observed discovery source remains unclassified. On Ubuntu the idle worker writes a version and file identity receipt after successful installation. An external package replacement without matching evidence does not prove an automatic installation.

The new app records its start and the first confirmed result of the existing update observation. Elapsed time measures app start to observed reconnection, not input latency. An explicit connection action supersedes pending automatic recovery. Old builds may supply no previous version or trigger. If the replacement never reports back, the attempt can remain unconfirmed.

Wayland capture reuse and inbound input readiness are separate observations. The clipboard indicator shows current access only. The optional local history contains no device names, addresses, pairing keys, clipboard payloads or portal handles. Deleting it does not affect updates or trust. Existing clients ignore it. No new peer protocol is required.

## Desktop status refresh (g641)

One workspace clock drives mounted status panels. Independent reads can overlap across features but the same subscription cannot overlap itself. Native connection and updater events prompt targeted reads. Timed reads remain available if a notification is missed. Returning to the window refreshes visible state.

A hidden, settled workspace checks secondary status less frequently. New files and shelf offers can take up to 15 seconds to appear while hidden, plus bridge and OS scheduling time. Connection checks retain their existing cadence. During input switching the connection interval remains 250 ms. UI polling does not set the transfer rate or the automatic update schedule.

## Input check and handoff times (g642)

Open Diagnostics and expand Input check on the receiving PC. From the other PC, enter the pad, click, scroll, hold Right until it repeats, then release. Return and repeat in the opposite direction. The pad tracks only the five checks while open. Local actions also mark the pad. The separate remote count measures successful inbound actions from all peers since the first status sample. A batch of pointer movements can produce a single action. The count cannot attribute a particular event to a device.

Return control to complete a handoff. The sender measures boundary decision through grant receipt, request write through grant receipt, and local capture activation. The receiver measures entry preparation, request handling through first successfully applied dispatch, and that dispatch itself. These overlapping intervals include peer work and possible user delay. They cannot establish one-way network time or when the desktop rendered an event. Missing measurements stay unknown.

Wayland capture has one transport owner at a time. Reuse requires a pause acknowledgement. An expired package handover, changed display or retired helper requires a fresh capture. Desktop permission decisions remain with the portal.

## Core behavior

### Experimental Windows pre-sign-in connection

A pre-sign-in connection owned by a service and Winlogon input are wired from `internal/inputworker/login_runtime_windows.go` through `loginagent.RunConnection`. This experiment is separate from the MVP's sign-in startup. Supported behavior across reboot, lock, sign-in, post-sign-in ownership handoff, and grant revocation has not been verified. The code path alone does not establish physical device support. Extend the support boundary only after verification. See [ADR 0069](../adr/0069-pre-login-connection-owner.md).

### Desktop update progress

In g603, the workspace and Device updates show shared progress for APT and Windows app updates. It distinguishes safe deferral, installation, restart, new-agent verification, local or peer permission, and reconnection to the saved device. The optional desktop snapshot field `updatePhase` carries this view. Existing fields, peer protocols, and stored pairing remain compatible. A restart or permission timeout alone does not count as a completed reconnect.

### Development build updates from a paired device

- The update dialog prioritizes both versions, update eligibility, and transfer progress. Build identifiers and receive permission settings belong in collapsed details. Explain blocking states in the default view. Do not repeat a healthy Protected Input installation status here.
- A receiving PC explicitly grants a selected paired device permission to supply updates. The grant is separate from input control and can be revoked.
- The sending app transfers the distribution bundle it is running. The receiver verifies the files and stages them separately before safely disconnecting input and launching the new app and agent.
- Unsigned development builds must explain that an approved PC is trusted to supply executable code. Do not present them as official publisher-signed builds.
- The first version supporting this workflow must be installed manually on both devices. The receiver's management app must be running in a window or tray for automatic application.
- Keep the previous executable files and pairing data. Show and record transfer completion separately from verification that the new agent is running.
- Launching a newer build directly should safely disconnect the old connection, update the app, agent, and any installed Protected Input components, then reconnect to the same trusted device. Keep Windows administrator confirmation for Protected Input updates. Restore ordinary input after cancellation or failure. If the installation outcome is unknown, do not reinstall or reconnect.
- After update readiness, the native management loop attempts reconnection at most three times and for no more than 90 seconds. Verify the same distribution version and the saved device fingerprint. Do not send another request while connecting. Distinguish a peer-list read failure from a trust change. Poll uncertain requests without resending. Stop on disconnect from the app or CLI, selection of another peer, app exit, trust change, or confirmed installation failure. The agent rejects automatic requests arriving after a manual disconnect.
- Expiry of the update reconnect observation window is not a recovery failure while the healthy agent is connected or reconnecting to the same trusted device. Show actual progress without sending another request or restarting the agent. Preserve a no-resend decision for an uncertain request when control passes to automatic recovery. Keep the retry limit for actual failures and rejections.
- Automatic recovery, display-change recovery, Protected Input updates, and recovery after failed updates all respect manual disconnect intent. A temporary update disconnect neither creates nor clears that intent. Replacing an older agent uses its existing disconnect command. If replacement fails and leaves the old agent running, a manual reconnection may be required.
- When an automatic or display-change recovery request has an unknown result, stop restarts and resends and continue polling only. Keep this state until a real connection to the same fingerprint is observed or the user explicitly connects, disconnects, or requests recovery. Stop if the trust record changes.
- Persist manual disconnect intent in reconnect settings across agent replacement. Automatic connection checks the saved state and defers when it cannot read it. Do not show a failed save as success. An explicit user connection updates the saved state.
- Distinguish an absent reconnect file on first launch from a damaged file. An empty object, null, and missing required fields are not valid empty settings. Continue to read complete legacy records.
- Startup, scheduled recovery, and update continuation must not compete to send a reconnect request. The dedicated update continuation owns its pinned target and deadline. Other automatic entry points only observe a potentially sent request, and a terminal permission timeout stays visible rather than causing another prompt.
- A workspace may display recent capabilities advertised by a trusted peer independently of input readiness, clipboard activation, or peer-update permission. Missing metadata falls back to the existing behavior. The extended local status is opt-in, and these hints never authorize an operation.
- At sign-in, report a malformed reconnect file immediately. Check a transient read failure at most three times before reporting it. A saved manual disconnect and absent settings are not errors. Retry reads only, without editing settings or resending requests.
- Before refreshing Protected Input while connected, check the peer and its fingerprint. Keep the connection and defer refresh if lookup fails, the fingerprint is missing or duplicated, or pairing is in progress.
- Preserve Protected Input refresh and reconnection results separately. A failed refresh must not mask an uncertain connection result, manual disconnect, or fingerprint change. Periodic reads do not clear results. A new refresh or explicit connection, disconnect, or recovery operation resets them. Show a concise message only when needed, and do not label an accepted request a completed connection.
- For an automatic refresh, record installation cancellation or failure as it occurred. The policy permitting ordinary agent startup or recovery is separate from installation success. A retry requires an explicit user request.
- If agent shutdown was verified before the refresh callback, recover the agent after a deferred, cancelled, or failed installation without requesting another installation. Defer recovery while installation is running or shutdown remains unverified. Once recovery readiness is confirmed, allow reconnection to the same trusted peer and keep the installation result.
- On startup, evaluate installation failure and agent readiness separately. Once agent recovery is confirmed, continue startup registration and sign-in reconnection preparation without losing the installation result. A new sign-in connection cannot bypass an already-sent request whose outcome is uncertain or rejected.
- For a deferred installation after verified agent shutdown, the existing management loop observes completion for up to five minutes. If completion is verified, resume agent recovery and preparation once without requesting another installation. Before reconnecting, check the original fingerprint and manual disconnect intent again. Do not repeat recovery failures or uncertain requests.
- When the five-minute wait expires, explain that automatic checks have ended and how to refresh and connect. Keep this message on later reads and separate it from the installation result. Late readiness does not replay the expired connection request.
- If a user-initiated connection enters deferred installation, preserve the requested alias and fingerprint. Do not switch to another sign-in peer after installation. Before connecting, recheck manual disconnect and current trust.
- A transient management lock conflict does not clear the peer list or selection. Show a busy message without automatically resending the request.
- After deferred installation, distinguish completed agent recovery from confirmed reconnect readiness. For transient state or trust read failures, continue polling the original peer until the original deadline. Do not repeat recovery or startup registration. Do not resend a connection request that may have been transmitted.
- Poll at five-second intervals only when the startup lock could not be acquired before recovery. Preserve the original target and five-minute deadline. Stop on manual disconnect or expiry.
- If recovery fails, explain that automatic connection stopped and how to save diagnostics and explicitly retry. Do not rewrite the installation result as a recovery failure or show an ended recovery as still waiting.
- Preserve current Protected Input state separately from the last installation attempt. Automatic checks and manual refresh do not erase a cancellation or failure. Re-entering automatic preparation in the same app returns the recorded failure rather than rerunning installation. If current state is healthy, do not display an old failure as an active problem.
- Clear an older agent preparation error after verifying the current build, healthy state, and distribution files. The check alone does not restart the agent or request a connection. Keep installation results, diagnostics failures, and auto-connect settings errors.
- After 30 seconds, the next read rechecks Protected Input readiness, absence, or uncertainty in the background. Reads do not start the service or install it. Preserve recorded cancellation and failure.
- Do not display unknown Protected Input state as ordinary input. Distinguish preparation in progress from a failed check. Hide install and refresh actions while state is unknown. Show the ready notice only when ordinary input is the active path.
- Manual refresh requests a new Protected Input check without waiting for the cache to expire. Periodic reads use the cache and coalesce duplicate checks. Refresh alone does not install, recover the agent, or change connections. Preserve the previous installation result separately.
- The initial Protected Input check and the pending installation completion check run in the background. Poll pending state no more than once per second. Native startup preparation waits only for an in-progress read-only check, with cancellation. Existing deferral rules still apply while installation is in progress.
- Recovery checks after deferred installation share the same read-only operation. Cancel callers waiting for completion at the deadline or on disconnect. Keep only one slow check in flight until it finishes. Do not install or recover as part of the check.
- Preserve the selected peer fingerprint from the connection request through session preparation. If the fingerprint changed, do not connect and ask the user to select the peer again even if its alias stayed the same.
- Distinguish acceptance of a connect request from saving settings for the next launch. A save failure alone does not disconnect or resend. Report it in the app and CLI. The agent preserves that failure until a later save succeeds.
- Before sending a post-update reconnect request, retry state and trust read failures within the existing time and attempt limits. After sending, a lost response or failed status check leaves the result unknown and permits polling only.
- If applying a received update returns an explicit busy response, make at most three attempts at five-second intervals. Do not retry a lost response. Use separate diagnostic codes for readiness check, session change, and claim failures. Send an exact matching unapplied job failure back to the sender.
- Expiry of a pending receive job does not depend on polling from the app. New transfers, receive operations, and status exchanges discard expired unapplied jobs. Keep the separate existing bounds for jobs already applying.
- Background receive-apply checks wait for the same lock used by connection and recovery operations. Limit the wait to 15 seconds and cancel on app exit. Periodic polling must not cause every check to be skipped. Duplicate UI operations keep their immediate busy response.

### Input control

Reopening settings rereads actual startup and update settings. Read keyboard status only when the user expands its settings section. Show update checks as in progress immediately and coalesce duplicate requests. Only a newer build can be sent to a peer. If an existing connection blocks device enrollment, explain that it must be disconnected first.

If changing startup fails, verify restoration of both the affected startup setting and the recovery task. Keep unverified restoration as an error. Distinguish disabled automatic updates from a failed download. A completed download is not the same state as waiting to apply. If automatic updates are off, keep the files and explain they can be applied after enabling the setting. Do not promise automatic application while reading settings or after a read failed. Reread the saved setting immediately before applying an update.

If the user reenables automatic updates or requests a check while cancellation is in progress, run one fresh check after cancellation finishes. Discard it if they disable automatic updates again or exit. Treat an unavailable setting as distinct from off and prevent changes while it cannot be read. Use the same update notice in the main view and settings. During lookup, do not use an old value to promise automatic application.

Show a failed or cancelled recheck separately from the status of a retained, verified download. Verify the retained bundle again on a fresh check and immediately before application. Reading settings at startup is not an error. If the user launches a newer version directly, show replacement preparation, waiting, and failure in the main view. A retry revalidates the original opened files and does not accept an arbitrary path.

Show the existing window before waiting for preparation on a replacement request. If replacement status lookup fails, preserve the last known result but show that current status is unavailable and disable retry. After a launch failure, compare the saved copy with the original bundle's hash before reusing it. Do not apply a changed copy or create more copies on each retry.

Track requests to open a peer app per device. When the device is reselected, continue polling with the same request ID and deadline. An expired record must not prevent a new request from being saved.

1. Both devices establish trust through explicit user confirmation.
2. The source detects handoff intent at the configured screen edge.
3. The source suppresses only the relevant physical input after the destination confirms it is ready.
4. Only one direction and one destination can hold the active control lease.
5. Emergency release, disconnection, suspend, lock, process exit, or state mismatch revokes the current lease.
6. Both sides run `ReleaseAll` to release held keys and buttons and return to `LOCAL`.
7. Reconnection starts a new session rather than carrying the old lease forward.

The optional Protected Input service with an installed agent of the matching build provides an input path to elevated apps and the Windows PIN dialog. It requires verification of the service, pinned executable image, peer, and a new lease. It does not collect PINs or screen content. For g116–g118, users reported success with ordinary input and Esc or Cancel in the PIN dialog on the Phase 0 laptop pair. Those reports do not cover entering a PIN or every security screen. Remaining installation and official distribution requirements are tracked in #16.

## Safety invariants

- Never suppress source input before the destination is ready.
- Never forward synthetic input back to the peer.
- Never guess at ordering or replay input with uncertain delivery.
- Physical input at the destination takes precedence over remote input.
- The GUI does not forward real-time input or own the control lease. The Phase 0 product projection was Go/Win32.
- Never log raw key input, mouse trajectories, clipboard contents, or screen contents.

## Deferred decisions

- Supported Windows versions and CPU architectures.
- Input capture using only a low-level hook, a combination with Raw Input, or a small native module.
- Control payload encoding.
- Product transport certificate renewal interval and experience.
- Edge sensitivity, dwell, pressure, and latency budget.
- Emergency release key combination.
- Installation scope, code signing, and firewall rules.

## Acceptance criteria

- During Phase 0, verify input capture, suppression, injection, synthetic input detection, and abnormal exit recovery on four physical target laptops.
- A forced device or network disconnection does not take away local input.
- Keys and buttons are not left held on the remote device after disconnection.
- Exiting the GUI does not interfere with safe shutdown of an active input session.
- Diagnostics do not contain raw user input.
- **Save diagnostics** saves a fresh local report and automatically requests a fresh report from the connected peer. Both are collected on the requesting PC. No second click is required on the peer.
- Identify the peer from the agent's current session and trust state. Do not count old reports. Report completion only after confirming two fresh files for the same request ID.
- If there is no connected peer, save local diagnostics only. Distinguish local success from a peer response failure, timeout, or unsupported version. Checking the same request does not start collection again.
- Saving and polling diagnostics do not block the UI. Relaunching the app resumes polling saved requests. **Open diagnostics folder** selects the local file for this collection. Do not report success if either the record or the actual file is missing.

## Phase 0 assumptions

At the start of Phase 0, the only confirmed device fact was that the target computers ran Windows. Windows 11 x64, administrative rights, an alternate network for public Wi-Fi, and disallowing handoff while a key is held were proposed by the external design package and were assumptions to verify, not product guarantees.

See the [isolated v1 transition](v1-transition.md) for the preview boundary and release gates.

## Desktop reliability review

See [delivery evidence](desktop-delivery.md#follow-up-review) and
[optional local name](../desktop/address-recovery.md#optional-local-name-on-the-connecting-pc).
Workspace backup replaces one protected local snapshot of profiles, labels,
members and default targets. Before restoring, review the saved defaults.
Both current and reviewed profile digests must still match and the saved
members must be paired. Restoration cannot restore pairing keys, grants,
connection addresses or an active input lease. A clipboard choice is a
per-peer reminder. Enabling sharing always requires an explicit choice.

### 1.0 작업공간 전환 실험

격리된 TEST 프로필에서 승인된 두 기기만 새 입력 규격을 사용한다.
양쪽의 기존 제어권 해제와 동일한 전환 결정이 필요하다. 구형 연결 명령은
새 원장의 소유권을 변경할 수 없다. 로컬 비상 정지와 조회는 유지한다.
[설계와 검증 범위](../adr/0074-workspace-v3-preview.md) 및
[명령 절차](../cli/command-contract.md#10-전환-실험용-명령)를 따른다.

### 1.1 첫 클릭 위치 확인 실험

양쪽이 동의한 한 조에서만 첫 버튼 누름 전에 수신 PC의 위치 확인을 기다린다.
설치형 Windows 입력과 Ubuntu X11의 단일 화면이 대상이다. 현재 Wayland 입력
장치에서는 실제 위치를 읽을 수 없어 1.1 확인과 1.2 대체를 승인하지 않는다.
위치 확인에 실패하면 클릭을 다시 보내지 않는다. [활성화와 복귀 절차](../cli/command-contract.md#11-첫-클릭-위치-확인)를 따른다.

### 1.2 대기 중인 이동 대체 실험

양쪽에서 한 연결에 동의하면 아직 처리하지 않은 연속 이동을 화면 경계까지
반영한 마지막 위치로 바꾼다. 클릭·키·휠을 넘어서 묶지 않고 드래그는 순서를
유지한다. 이미 시작된 OS 호출을 취소하거나 미확인 클릭을 재전송하지 않는다.
[측정과 복귀 절차](../cli/command-contract.md#12-대기-중인-이동-대체)를 따른다.

### 1.3 두 조 동시 입력 실험

한 작업공간에 네 기기를 두 쌍으로 고정한다. 첫 조가 사용 중일 때 남은 두 기기가
승인하면 둘째 조가 합류한다. 키 상태와 연결 종료는 조마다 따로 처리한다.
한 대가 빠져도 다른 조의 기기로 자동 전환하지 않는다. 공유 배정 불일치를 감지하면
연결된 두 조를 중단한다. 파일과 클립보드 권한은 그대로 유지한다.
[승인과 복귀 절차](../cli/command-contract.md#13-두-조-동시-입력)를 따른다.

### 1.4 제어 대상 맞교환 실험

A–B와 C–D를 A–D와 C–B로 바꾼다. 새 경로를 허용한 네 기기가 같은 제안을
승인하고 기존 입력을 해제한 뒤 두 새 짝이 모두 준비되어야 입력을 시작한다.
시작 시각은 다를 수 있다. 확정 전에는 네 대가 취소할 수 있고 확정 뒤에는
새 교환으로 되돌린다. 파일과 클립보드 권한은 옮기지 않는다.
[거래 확인과 복구 절차](../cli/command-contract.md#14-두-조의-대상-교환)를 따른다.

교환 후 진단 화면은 현재 배정된 상대에게 조 ID와 입력 세대를 표시한다.
입력 세대는 설치 빌드 번호와 별개다. 취소되면 해당 교환 직전의 배정을 표시한다.
