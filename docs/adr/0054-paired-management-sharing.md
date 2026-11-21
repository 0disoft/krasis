# Paired management sharing

Status: accepted

## Diagnostic delivery

An explicit local diagnostic export also queues the sanitized support snapshot
for the selected paired device. It does not grant update or clipboard permission.
The existing pinned mutual-TLS management channel remains independent of input
state. Every request rechecks current paired trust. No remote source path or
destination filename is accepted.

Local authenticated POST `/v1/diagnostic-transfer` accepts only a peer fingerprint.
The resident agent exports its own logs. The management route of the same name
uses POST to upload, GET to pull, and PUT to acknowledge durable receipt by job ID.
There is one outgoing snapshot, capped at 5 MiB, expiring after one minute.
Retries retain the same ID; duplicate receipt is idempotent within the process.
Old peers return unsupported; network loss retains local export and expires the job.

The receiver reprojects the support schema, source names, fixed event codes and
validated boundary fields. Unrecognized data never reaches the saved document.
One file per paired certificate is atomically replaced in the diagnostics folder:
`support-peer-<fingerprint>.json`. No received content is executed. Success means
receiver storage acknowledgment, not merely bytes written to a connection.

Tests cover trust rejection, peer binding, duplicate delivery and sanitization.
Two-PC delivery and native UI presentation require manual verification.
From generation 96, `diagnostics collect ALIAS` exports this PC's own support
snapshot and requests a fresh snapshot made on the peer. The request is bound
to the authenticated peer certificate and a random 32-hex request ID, expires
after one minute, and is not a general remote-command endpoint. The connector
posts the request when it initiated collection; otherwise it polls the
listener's request offer. The peer exports only its own allowlisted event log,
then returns it over the existing diagnostic transfer route with that request
ID. The requester reports success only after storing the matching response.
Duplicate polls retain one outgoing response. A lost START response is not
automatically retried, and a pending result can be checked by request ID.
From generation 73, each local log is capped at 1 MiB with one previous file;
runtime summaries are recorded once per minute and on session shutdown. This
extends the event history without claiming a fixed retention duration. A g72
receiver still rejects snapshots above its 1 MiB limit until it is updated.

## Clipboard

Local copy notification is separate from shareable payload. Excluded, unsupported
and oversized copies advance the local epoch and discard older pending remote
values without sending content. An in-flight remote receive checks that epoch
again before publishing. Agent acknowledgement consumes the notification; a
failed local API request retains it for retry. Remote-marked writes do not become
new local copies.

File preparation runs in a hidden, disposable invocation of the same executable.
Selected paths use closed stdin and archive output is size-bounded. Settings
changes do not wait for traversal/read/compression: the worker observes the
sharing epoch, cancels its process on a changed copy or shutdown, and discards
late results. The parent joins cancellation; no file I/O task survives UI exit.
This also interrupts native opens that cannot cooperatively inspect a context.

Network transfers bind their cancellation to copy ID and local selection/copy
epoch. Notifications cancel only after the binding actually changes; progress
and acknowledgements alone do not interrupt a transfer. A newer local copy
cancels older file traffic so short text cannot wait behind its 60-second budget.
Receive completion rechecks the advertised remote ID/format/size and local epoch
before publishing. A local change also suppresses the already-advertised old
remote ID so an ignored transfer cannot be fetched again and overwrite it.

Clipboard sharing is independently opt-in, persisted for one selected paired
certificate on each device. Update permission never grants clipboard access.
The GUI explicitly warns about secrets; applications marking clipboard content
`ExcludeClipboardContentFromMonitorProcessing` are excluded. Unicode text is
limited to 64 KiB UTF-8 and rejects NUL or invalid UTF-8. PNG and ordinary
uncompressed DIB images are bounded to 40 MiB and 10 million pixels. Explorer
file and folder lists are transferred as a bounded 64 MiB ZIP of actual file
bytes, with at most 512 entries and no reparse points, symlinks or special files.
Both archive size and total extracted bytes obey the 64 MiB bound. Transfers
above the former 40 MiB bound require generation 72 on both devices, including
when compression makes the archive itself smaller than 40 MiB.
File contents are unpacked into a private local clipboard directory on the
receiving PC and eligible for removal after 24 hours at startup, hourly, or on file reception.
Current clipboard file and folder references protect their entire staging
directory. Cleanup scans at most 512 entries and quarantines at most four
unreferenced directories per sweep. It checks a 20ms budget between quarantine
operations, closes the clipboard before recursive deletion, and retries failed
delete-* directories on a later sweep. It skips cleanup if it cannot read the
clipboard. Text and image clipboard content is
never persisted or logged by Krasis; file content is never logged.

The authenticated local `/v1/clipboard` API provides ENABLE, DISABLE and SYNC.
Both agents advertise permission and latest change metadata in management status
before transporting content on `/v1/clipboard`. Random change IDs bind requests,
receipts and duplicate suppression. One outgoing and one incoming value are kept
in memory with 15-second and 10-second deadlines for text and images, or
75-second and 60-second deadlines for files. There is no offline replay.
Local clients opt in to binary image and file responses using the clipboard
media type in Accept. Binary uploads use the authenticated
`/v1/clipboard/binary` route with the same request validation and format limits.
Frames carry bounded JSON metadata followed by raw bytes. Clients use the
existing JSON upload when an older agent rejects the binary route with 404.
Concurrent local copies win over pending remote copies; simultaneous conflicting
copies may require copying again rather than silently choosing a device winner.
Image and file metadata is advertised only to peers that support each format;
older agents continue to exchange supported formats. Upgrading from a version
whose consent did not include files resets clipboard sharing until the user
enables it again on both PCs.

Native clipboard sequence is checked while the clipboard is open before a remote
write, preventing an in-flight response from replacing a newer local copy. A
remote-format marker and the exact post-write sequence prevent echo. The GUI
acknowledges an incoming ID after SetClipboardData succeeds. Network receipt only
means the bounded agent inbox accepted the content, not that an app pasted it.
Enabling/restarting baselines the current clipboard without transmitting it.

The desktop host publishes its native UI window handle at runtime readiness,
including hidden startup windows, and clears it at shutdown. The clipboard worker
checks that the handle is live and belongs to this process. Window title changes
(including a pending version replacement) do not stop sharing or reset its
sequence baseline. A missing or replaced owner resets the baseline before any
new clipboard sampling; renderer data cannot select the owner.

From g207 the native owner subscribes to WM_CLIPBOARDUPDATE and wakes a
coalesced worker rather than waiting for its 750ms fallback. The authenticated
local `/v1/clipboard/wait` API long-polls a counter for up to two seconds so a
received payload wakes the destination owner. The counter contains no content
or identity. The paired `/v3/clipboard-status` API waits up to one second;
local copies interrupt the connector's wait. A dedicated TLS connection and
separate server gates keep bundle and diagnostic transfers out of this path.
Peers older than g207 use `/v2/status` with a bounded 200ms fallback. Missing
agents retain the owner's periodic fallback; notifications never start or
recover an agent. Shutdown cancels and joins the workers and removes the native
listener. These notifications preserve the existing opt-in, size, sequence,
desktop and echo checks.

Only the unlocked Default input desktop is used. No clipboard read or write is
attempted on lock/secure desktop. The GUI heartbeat permits transport for five
seconds; an already-authorized text or image request has a twelve-second deadline,
while a file request has a sixty-second deadline. Content copied
before locking can therefore finish an already-admitted transfer, but locked
  desktop contents are never sampled. The GUI must remain running or in tray.

Receive admission and publication check absolute transfer deadlines as well as
cancellation, including the original network context's earlier deadline. A late
read, validation or state-lock wait cannot publish a payload or receipt after
that budget, even if a timer callback is delayed. Failed receives release their
slot and leave the copy ID retryable; completed copies still require no body
reread. This does not shorten admitted transfers to the GUI heartbeat lifetime.

Unit tests cover opt-in, cross-peer denial, revocation, expiry, duplicate IDs,
local-copy conflicts and malformed content. Native clipboard ownership, lock and
unlock, and two-PC copy/paste remain manual checks.
