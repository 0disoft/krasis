# Recovering from a LAN address change

Since g122, when a connection attempt fails, the connector can search the private IPv4 LAN for a new address for the paired listener. It does not add discovery or extra connections to a working saved address.

- UDP port `45874` replies to a random 16-byte nonce with the input TCP port only. It does not advertise fingerprints, aliases, device names, certificates, or PINs. Treat each reply as an untrusted routing hint.
- Discovery runs for 1.5 seconds, considers at most eight candidates, and runs no more than once per 15 seconds after failure. The acquisition attempt is limited to 12 seconds. The saved address gets up to five seconds for TCP or seven seconds including TLS. Each new candidate gets up to one second for TCP and TLS combined.
- Candidates use the saved TCP port and private or loopback addresses only. They must pass the existing mTLS certificate pin, TLS role, expiry, and current trust checks. Input is never sent to another identity.
- An authenticated replacement is saved only if the peer fingerprint and previous profile still match. The update preserves edge, re-entry distance, trust, and input permissions and does not overwrite concurrent edits.
- The listener follows private IPv4 changes on its original network adapter. If the address disappears, the pending accept wakes and the listener is recreated during reacquisition. It is not recreated for an unchanged address. A missing adapter or several candidate addresses requires a manual choice.
- The management channel picks up the reconciled profile. A new connection does not reuse an old lease or held input.

Discovery requires two participating devices with connection intent enabled on the same private IPv4 LAN. A blocked UDP broadcast, network isolation, IPv6, a different subnet, or a different adapter can require a manual address update. Krasis does not change the firewall or security policy automatically. Older peers that do not advertise can still connect through a working saved address.

Diagnostics use these codes without recording raw addresses, adapter identifiers, or certificates: `address_discovery_started`, `address_discovery_unavailable`, `address_candidate_rejected`, `address_discovery_confirmed`, `address_discovery_exhausted`, `address_save_failed`, `address_advertisement_unavailable`, and `address_listener_rebound`.

Local cases cover UDP loopback, nonce and public-address rejection, mTLS identity matching, compare-and-save, listener wake-up, and identical-address recovery. Physical DHCP and firewall testing remains separate under [#70](https://github.com/0disoft/krasis/issues/70).

## Identify both roles before a physical check

The machine with the physical keyboard is not necessarily the machine that initiates TLS. If the remote role shown by `trust list` is `CONNECTOR`, the local machine is the listener, and its stored address is its bind address. If the remote role is `LISTENER`, the local machine is the connector. Change the listener's address and observe discovery on the connector. A listener observing its own broadcast does not prove that its peer found it.

An unchanged DHCP renewal only checks that Krasis avoids needless reconnection. A test of address migration needs a known available address on the same private LAN and adapter, plus a rollback plan. No ping response is not evidence that an address is free. Preserve roles, trust, edge position, and re-entry distance, and collect diagnostics on both machines before and after the change.

The g136 unchanged-address case is described in the [physical test record](../experiments/results/2026-10-03-g136-address-recovery.md).
