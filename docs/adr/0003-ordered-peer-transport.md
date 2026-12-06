# ADR 0003: Use one ordered peer transport with bounded frames

- Status: Accepted
- Owner: cherr

## Context

Krasis must preserve the semantic order of control leases, heartbeats, and input events. If control and
input are first divided into independent connections, a protocol is added to recombine the failure and
reconnection sequences of different connections. Conversely, if transport interprets a message or payload
with no size limit, the input hot path and security boundary are mixed.

## Decision

- MVP peer session uses one ordered byte stream.
- The actual network connection delivers frames only after passing TLS 1.3 mutual authentication and
  `krasis/1` ALPN negotiation. Transport fixes the SHA-256 fingerprint of the verified leaf certificate
  and the `LISTENER`/`CONNECTOR` role based on EKU to `AuthenticatedPeerContext` and transmits it to the
  session and authorization policy. Certificate issuance, user pairing confirmation, fingerprint
  allowlist, and revocation methods are `UNDECIDED` until ADR.
- A wire frame places an opaque payload after a fixed header with magic, protocol version, message kind,
  reserved flags, and payload length.
- The payload is up to 65,536 bytes. This value is an initial line of defense to limit the memory usage
  declared by the peer while leaving enough room for the small control/input message, and can be reduced
  after measuring the actual payload.
- Undefined version, message kind, flags, oversized payload, and truncated frame are connection errors. Do
  not guess or replay partial frames.
- Only the `CONTROL`, `INPUT`, and `HEARTBEAT` types are distinguished by transport. Payload serialization
  and Windows input code mapping are not determined by this ADR.
- Writers within one session are serialized. Multiple goroutines do not mix frames directly on the same
  writer.

`INPUT` payload version 1 contains session ID, epoch, sequence and normalization action in big-endian
binary. The session ID and epoch each have a maximum of 255 bytes, and the payload only allows the exact
length. If the action kind and field combination, reserved field, zero sequence, and trailing bytes are
invalid, it is not delivered to the runtime.

`HEARTBEAT` payload version 1 contains only a session ID of up to 255 bytes. Peer wall-clock or timestamp
are not transmitted, and only the local observation time of the receiver is used for liveness.

`CONTROL` payload version 2 contains command kind, session ID, lease ID, epoch and source boundary edge.
Only `LeaseRequest` is required to include `LEFT` or `RIGHT` edges, and grant, reject, and revoke must not
have edges. The destination confirms the inbound lease and grant only after placing the source's `RIGHT`
request to the inside left of the local virtual desktop and the source's `LEFT` request to the inside
right. Undefined edge codes, prohibited fields for each command, length mismatch, and reserved fields are
payload errors. Compatibility with version 1 control payload is not maintained as it is a pre-release
contract.

## Results

The order between control and input can be described in a single stream, and a memory upper limit can be
applied before frame decoding. Instead, there remains the possibility of head-of-line blocking, where
large inputs slow down the heartbeat. Only when this problem is confirmed in actual two-device
measurements, independent channel and cross-channel epoch rules are introduced into the new ADR.

`net.Pipe` loopback verification verifies framing and sequencing, but does not verify TLS, Wi-Fi failures,
firewalls, delays or packet loss.

TLS loopback verification verifies both certificates, TLS version and ALPN. The test certificate is
created only in memory and does not replace product pairing and certificate storage.

The prepare·commit·rollback order of destination cursor movement before grant and network write failure
compensation are supplemented by ADR 0009 with the subsequent effect contract of this decision.
