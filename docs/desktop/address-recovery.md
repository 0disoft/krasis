# Recovering from a LAN address change

Since g122, when a connection attempt fails, the connector can search the private IPv4 LAN for a new address for the paired listener. A fast saved-address success needs no discovery. A slow success can overlap with discovery but never with another TLS connection.

- UDP port `45874` replies to a random 16-byte nonce with the input TCP port only. It does not advertise fingerprints, aliases, device names, certificates, or PINs. Treat each reply as an untrusted routing hint.
- Discovery runs for 1.5 seconds, considers at most eight candidates, and observes a 15-second cooldown after failure on an unchanged path. The acquisition attempt is limited to 12 seconds. The saved address gets up to five seconds for TCP (three on the first discovery-enabled dial after a path change) or seven seconds including TLS. Each new candidate gets up to one second for TCP and TLS combined.
- Candidates use the saved TCP port and private or loopback addresses only. They must pass the existing mTLS certificate pin, TLS role, expiry, and current trust checks. Input is never sent to another identity.
- An authenticated replacement is saved only if the peer fingerprint and previous profile still match. The update preserves edge, re-entry distance, trust, and input permissions and does not overwrite concurrent edits.
- The listener follows private IPv4 changes on its original network adapter. If the address disappears, the pending accept wakes and the listener is recreated during reacquisition. It is not recreated for an unchanged address. A missing adapter or several candidate addresses requires a manual choice.
- After a successful private IPv4 bind, Krasis stores a local digest of the peer, endpoint, interface name, hardware address and network prefix. After restart, if the old address is gone, a matching adapter can be recovered even if its interface index changed. The listener still needs a unique private address. No raw adapter identifier is added to the connection profile or diagnostics.
- On Linux, a second UDP socket receives directed broadcasts for the selected subnet. Replies come from the listener IP and only go to callers on that subnet. The input TCP listener remains bound to the selected host address.
- The management channel picks up the reconciled profile. A new connection does not reuse an old lease or held input.

Discovery requires two participating devices with connection intent enabled on the same private IPv4 LAN. A blocked UDP broadcast, network isolation, IPv6, a different subnet, or a different adapter can require a manual address update. Krasis does not change the firewall or security policy automatically. Older peers that do not advertise can still connect through a working saved address.

If the address changed before the first successful bind with this version, there may be no saved adapter digest. Verify the listening address manually once. A changed hardware address, adapter name or subnet can also require a manual choice. During reconnection the desktop distinguishes a failed bind, waiting for the connector after a rebind, unavailable discovery and failed address persistence.

Diagnostics use these codes without recording raw addresses, adapter identifiers, or certificates: `address_discovery_started`, `address_discovery_unavailable`, `address_candidate_rejected`, `address_discovery_confirmed`, `address_discovery_exhausted`, `address_save_failed`, `address_advertisement_unavailable`, `address_listener_ready`, `address_listener_bind_failed`, and `address_listener_rebound`.

Local cases cover UDP loopback, nonce and public-address rejection, mTLS identity matching, compare-and-save, listener wake-up, and identical-address recovery. Physical DHCP and firewall testing remains separate under [#70](https://github.com/0disoft/krasis/issues/70).

## Identify both roles before a physical check

The machine with the physical keyboard is not necessarily the machine that initiates TLS. If the remote role shown by `trust list` is `CONNECTOR`, the local machine is the listener, and its stored address is its bind address. If the remote role is `LISTENER`, the local machine is the connector. Change the listener's address and observe discovery on the connector. A listener observing its own broadcast does not prove that its peer found it.

An unchanged DHCP renewal only checks that Krasis avoids needless reconnection. A test of address migration needs a known available address on the same private LAN and adapter, plus a rollback plan. No ping response is not evidence that an address is free. Preserve roles, trust, edge position, and re-entry distance, and collect diagnostics on both machines before and after the change.

The g136 unchanged-address case is described in the [physical test record](../experiments/results/2026-10-03-g136-address-recovery.md).

### Recovery before a first successful listen

PIN pairing on the listener and an explicit local connection edit now attempt to save the adapter hint immediately. If the hint is missing after an address change, the desktop can offer **Restore listening on this network** during a bind failure. Use it only on the original trusted LAN. This opt-in operation only writes an adapter hint for the current session peer when exactly one eligible address matches the saved private subnet. It does not grant input permission, change the remote identity, or change firewall settings. The next ordinary retry must bind before it can persist the address. If selection fails, reconnect the original adapter or use the existing manual connection settings while disconnected. Older agents may lack the confirmation action.

## Optional local name on the connecting PC

In Device list, expand the details of the listening peer. Enter its single-label
`.local` hostname and save. Clear and save to forget it. The connecting PC stores
the hint per paired fingerprint under its protected local preferences. The name
is passed to the OS resolver only during recovery and can be visible to the LAN.
OS support for local name resolution varies. No service is installed.

During recovery, the connector also allows 750 ms within the existing
attempt deadline for resolution. One unambiguous, private IPv4 address on a local
subnet containing the previous address is eligible. The port stays fixed. Discovery
still works without a hint. The connector requires the paired TLS principal and
listener role and rechecks the old endpoint before saving. The listener must still
be able to bind. A workspace selection does not fix a failed bind.

## Connection intent and recovery in g656

The resident agent arbitrates automatic desktop requests and peer retry signals
under the same session lock. Only one request can start a session. A manual
disconnect cancels the saved intent. A maintenance pause keeps it for the
update handoff. Automatic requests with persisted settings must match the
saved alias and fingerprint, including after preflight. Changing or removing the
saved target during preflight prevents automatic launch. A pinned initial
handoff can precede the first saved connection without rearming a paused
watcher. Use an explicit local
connection to choose a new target. Existing resume files need no migration.

A protected desktop transition can restart the transport inside one session.
Callbacks from the previous attempt cannot publish state into the replacement.
A revoked or missing trust record or emergency release excludes the session
from saved fault recovery.

Local agent diagnostics expose the most recent activation and failure in
`last_connected_unix_ms` and `last_failure_unix_ms` when observed. The
`last_failure_<reason>` counter marks only the latest classified failure.
These values reset with the agent, contain no peer identity and do not grant
permission to reconnect. The existing timestamped event log remains available.

## Retry timing in g657

Ordinary transport failures use the existing 250 ms, 500 ms, 1 s exponential
schedule with up to 20% jitter and a 30 s cap. A session lasting 30 s resets
the short-session failure count. Failed attempts to acquire a connection
have their own counter.

When the local link is known to be down, a socket reports access denial, or
the endpoint rejects a certificate or protocol, the next probe uses the
long interval (24–30 s with production jitter). Unknown link observations
restore ordinary pacing for the next decision. A different machine at an old
address cannot revoke local trust. A missing or revoked local pairing stops
the retry loop. Check the saved device and pairing before reconnecting.

A network restoration can interrupt the wait. An authenticated management
exchange can also wake a pending wait when the selected peer first appears
or returns after its six-second online window. Routine refreshes and other
devices cannot wake it. These signals do not start another session, interrupt
an active dial, or override manual disconnect. The event
`peer_online_retry_woken` identifies a peer-triggered retry in local logs.

## Overlapping address discovery in g658

The connector tries the saved endpoint first. If it fails immediately or is
still pending at 500 ms, eligible LAN discovery and the optional local name
lookup can run together. A saved-address success cancels and joins outstanding
lookups. A failed dial can reuse their results without another discovery wait.
The existing TCP, TLS, candidate count and overall deadlines still apply.

A detected path change, Wi-Fi roam or link restoration lets the next recovery
search proceed without waiting out the old path's cooldown. If the path changes
during prefetch, the connector discards those results before candidate selection.
Fresh name and LAN results precede the last two successful endpoints kept in
memory for this peer by the current dial source. Closing the session discards
this history. Only the confirmed address persists, using the existing profile
format. Every alternate endpoint still requires the same peer and listener role,
and the stored address is checked again before replacement. Rolling back to g657
restores sequential lookup with no data migration.

## Network and desktop wake-ups in g659

Windows IP Helper interface, unicast address and route notifications and
Linux route netlink link, address and route messages request a fresh sample.
A 150 ms window groups bursts. A usable path can shorten the current retry
wait and invalidate the discovery cooldown even if only the route changed
(for example a VPN switch). The OS still chooses the outbound route. No
notification authenticates an endpoint or tears down a healthy session.
The listener rechecks its selected adapter separately and retains an unchanged
bind. Moving to an unrelated adapter can still require manual selection.

The Windows desktop listens for resume and session unlock through its lifecycle
window. The Linux desktop watcher listens for logind resume, session unlock
and a cleared LockedHint. These signals advance the next normal readiness
check, including after the resident agent stopped for suspend. They cannot
override a manual disconnect, authorize input, or clear a recovery block.

If a subscription fails or a notification is missed, the existing periodic
checks remain active (network 2 s, listener 1 s, desktop 1.5 s on Windows
and normally 2 s on Linux). A Wi-Fi roam with no route notification relies
on the existing platform sampling capabilities. Reverting to g658 removes
these subscriptions without changing profiles or stored recovery intent.

## Joining a reconnecting peer in g660

Only the selected peer receives the optional `retrySession` hint over the
authenticated management channel. The opaque ID stays constant through backoff
and changes after a successful connection followed by another loss, or after a
new agent starts retrying. It is never saved or used as authorization. It can
be omitted to keep the existing 2 KiB status limit. Older agents can still
signal a retry through `inputState` alone.

Normally, a local idle agent checks every three seconds. It needs separate observations
spanning at least five seconds and no older than six seconds. One continuous
episode allows at most three assisted attempts, independently of the active
transport's own retry loop. A new ID, build, offline gap or intervening
non-retrying state starts a new observation window, including changes between
polls. Repeated samples cannot spend or renew the budget. The watcher verifies
that the same episode is still fresh after preflight. With older peers, a
same-build restart without an observable gap may remain indistinguishable.

During Windows replacement, the new agent can receive the previous peer's
fingerprint as a scheduling hint. For up to 12 seconds it checks existing
authenticated observations every 250 ms, without extra network requests.
The first assisted attempt for that saved peer needs two distinct samples
of the same episode spanning at least one second. All admission checks and
retry limits still apply. A missing hint restores normal timing.

A simultaneous request for the same identity joins the current connecting or
reconnecting session. Completion belongs to that runner only. A replacement
cannot confirm an earlier request. A status mismatch alone cannot close a
healthy transport: its own authenticated disconnect, read failure or heartbeat
timeout owns cleanup. Explicit local stops and paused recovery block incoming
starts. Use a local connection request to resume. Updating and permission
prompts suppress assisted retries. Rolling back to g659 requires no data
migration and restores the older time-based retry window.

## Protecting input during resumable file transfers in g661

The desktop agent keeps the 250 ms heartbeat interval and the 2 s active
lease timeout. Only the existing authenticated input and heartbeat paths
can renew a lease. A file response cannot extend the deadline. Connection
loss, an expired lease and explicit disconnect still use normal cleanup.

For file scheduling, a heartbeat gap of at least 500 ms on receipt or
750 ms of silence while still sending triggers a slowdown. Four consecutive
150–350 ms receipt intervals clear the observed slowdown. Old evidence ages
out after 2 s and a new connection starts without prior samples. The file
control response can signal pressure with `X-Krasis-File-Pacing: yield`.
Older connectors require an exact `fast` response for acceleration, so they
fall back to standard pacing. No timing or input details are sent.

A connector entering slowdown due to heartbeat pressure defers the next
chunk by one control round. It continues scheduling resumable transfers at
one-second intervals while degraded. Existing in-flight work is not canceled.
A file control round longer than 150 ms or two successive round-trip changes
of at least 80 ms also reduce pacing. Recovery needs three consecutive
responses within 80 ms and at most 40 ms variation, followed by the usual
idle and acceleration checks. These measurements include peer processing.
They cannot establish packet loss or identify a particular Wi-Fi fault.

Rolling back to g660 restores the previous file pacing without changing
transfer checkpoints, lease deadlines or persistent settings.

## Feature readiness after reconnection in g662

The desktop runner rechecks display geometry and the paired trust anchor
before publishing the new connection. Native workspace sessions check before
acquiring their durable reservation. The existing display-change path retires
an invalid geometry so a replacement runner can reload the saved edge, span,
monitor slot and re-entry distance. The current inbound permission still
determines whether the desktop can receive input. A send-only device can
continue sending. No check here grants a lease.

A session that reports partial cleanup cannot retry. Confirmed recovery
requires stopped forwarding, joined workers, released native owners, an empty
pressed ledger and no cleanup deadline overrun. Old input queues belong to
the retired session. Failures before input workers start may have no report.

On acquisition the selected clipboard owner is notified and the file queue
is woken. Neither wake changes consent, retries an expired portal grant,
extends a checkpoint deadline, or replays a previous input event. Existing
file control workers reconcile verified offsets. The diagnostic details
distinguish waiting for a link, resuming, active transfers and expiry.
Clipboard access is shown separately for each desktop. Access does not
guarantee that a particular item was pasted. A local bridge sync and a fresh
peer observation must postdate acquisition to indicate current readiness.

Clients can request optional fields on POST /v2/workspace/readiness with
`X-Krasis-Feature-Readiness: 1`. The fields are `edge`, `clipboardLocal`,
`clipboardPeer` and `fileLink`. Older clients receive the prior shape.
The display uses only bounded status values, never a clipboard payload,
transfer path or session ID. Existing experimental recovery phases keep
their own readiness rules. Downgrading to g661 requires no schema migration.

## g663 — workspace and LAN route history

Windows and Linux connectors try a previously authenticated listener on
the current LAN for up to one second before dialing a different saved
address. This uses the existing 12-second acquisition budget, port check,
listener role, pinned certificate and conditional address update. Failed
hints are skipped during the remaining discovery pass.

The local workspace-routes-v1.json cache holds up to 24 private IPv4
endpoints and opaque keys derived from the active workspace, peer pin,
adapter MAC, subnet and default gateway IP and MAC. No SSID is read.
A named workspace must include the peer. Missing neighbor information,
multiple default gateways or unreadable settings disable the preference.
Changing a network identifier can cause a cache miss. Identical or cloned
identifiers can cause a wrong first attempt and never establish trust.
Only a matching authenticated connection can teach a route.

Workspace selection, input and file targets, monitor layout and listener
binding remain under existing controls. If discovery fails on shared Wi-Fi,
check client isolation or compare on a personal hotspot. Downgrading to
g662 ignores the cache. To clear history, stop the agent and remove only
workspace-routes-v1.json from its settings directory.

## g664 — recovery progress and manual retry

The Windows and Ubuntu workspace shows an inline recovery summary after
two seconds. Each interrupted connection gets one entry across repeated
backoffs. The count tracks scheduled retries. The countdown estimates the
next attempt and can end early on a link change or peer announcement.
After 15 seconds the panel adds troubleshooting advice and a diagnostics
shortcut. The toolbar retains Cancel connection.

Retry now wakes an existing backoff once. It cannot launch a runner,
switch peers or reverse a manual stop. The desktop calls RetryNetwork
using the selected alias and fingerprint. POST /v1/connection accepts
the RETRY_NETWORK action and requires both to match the current session
and stored profile. A completed request means a wake was requested,
not that a connection was established.

POST /v2/workspace/readiness returns optional progress only for clients
sending X-Krasis-Recovery-Progress: 1. The agent keeps the last five
finished or stopped episodes in memory across all peers. Diagnostics
shows only the selected peer's entries, including the last classified
failure for each. Restarting the agent clears history. Completion stays
visible for up to eight seconds, with separate input, clipboard and file
observations. A new address is reported only after a successful write.
Older agents omit progress and older desktops keep their existing controls.
Downgrading to g663 needs no stored data migration.

## g665 — repeatable recovery checks

Run `bash scripts/test-recovery.sh` from the checkout. The Windows and
Ubuntu CI jobs run this same suite. The script fails if a named test is
skipped, renamed or missing. The agent generation changes to g665 without
changing the protocol, database or on-disk settings.

| Scenario | Evidence and acceptance criterion |
| --- | --- |
| Link restoration, resume, peer return | Inject each ready observation and interrupt a 30-second backoff. Complete mutual TLS over IPv4 loopback 200 times per case. All must succeed. Nearest-rank P95 limits are 3, 5 and 5 seconds respectively. |
| Changed IP | Change the observed path, drop the old address's SYNs, overlap 1.5 seconds of discovery and simulate 50–200 ms of candidate I/O. Verify identity, one save and connection ownership. Require P95 within 5 seconds over 200 virtual runs. A separate test covers 100 same-adapter migrations. |
| Peer process restart | Kill the TLS listener subprocess, restart it on the same port and require the original supervisor to return to ACTIVE within 5 seconds of listener readiness. |
| Concurrent requests and repeated disconnects | Race local resume and inbound connect for 50 rounds. Require exactly one session start per round, completion of each runner and no state change from retired callbacks. |
| Long offline period | Advance one virtual hour with the link down. Without a native event the next usable sample must wake retry within 2 seconds. |
| Manual stop and update | Stop during backoff, reopen the saved intent with a fresh runner and verify manual stop blocks resume while maintenance permits it. The separate UI recovery fixture covers update promotion and cancellation. |
| Input and late traffic | Exercise held input cleanup, both directions of process loss, stale input rejection, feature readiness and recovery progress. |

In one local Linux run, the changed-path virtual P95 fell from 5.19 s to
3.19 s. The first saved TCP attempt on a new path now uses 3 seconds.
The next attempt on that path retains 5 seconds, so a slow reachable host
can still connect. The TLS, overall and alternate address deadlines are
unchanged. A peer-only IP change without a local path event retains the
original saved TCP budget. Reverting this policy needs no data migration.

The three loopback P95 values were 1.37 ms, 1.37 ms and 1.31 ms in that
run. Listener restart took 252 ms from readiness to supervisor activation.
These timings exclude outage duration, OS detection, radio association,
desktop permission prompts and feature startup. They measure controlled
recovery paths and cannot predict real Wi-Fi latency or field success rates.
The maintenance test does not install a release.
