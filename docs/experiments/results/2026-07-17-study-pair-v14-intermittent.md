# 2026-07-17 S-A/S-B v14 Intermittent round trip observation

- Verdict: `PARTIAL` — Input passing passes, some boundary transitions intermittently delayed or missing
- Overall Phase 0 Judgment: `IN_PROGRESS`
- Location: Study Cafe
- source: `S-B`, `connect`, `LEFT`
- destination: `S-A`, `listen`, `RIGHT`
- agent schema: `krasis.lab.agent-session/v14`
- crash guard schema: `krasis.lab.crash-guard/v1`
- build revision: `1a25f16b75ff3d6b5c76ca905e36810bdf7ebe24`
- build modified: `true`

## Purpose and Execution

With the v14 focus restoration cause measurement build, the operation of entering and returning from S-B
to S-A was repeated for `90s`. The heartbeat interval was `500ms`, and the peer timeout was `3000ms`.
Pointer, button and touchpad wheel transfers worked, but some boundary transitions did not occur
immediately and succeeded when tried again.

## Redacted result

| item | S-B source | S-A destination | Confirmation details |
| --- | ---: | ---: | --- |
| boundary/entry | intent `22` | entry `18` | `4` difference between intent and entry |
| capture lifecycle | activation/deactivation `11/11` | Not applicable | Activation `7` less than entry |
| pointer move | sent `1552` | injected `1519` | Verify forwarding behavior |
| button down/up | `7/7` | `7/7` | match |
| wheel | sent `155` | injected `155` | match |
| focus restore | restored `11`, failed `0` | Not applicable | v14 cause counter is all `0` |
| supervisor | active/failure `7/7` | active/failure `7/7` | Both sides `peer-session` |
| crash guard | remaining `0`, passed | remaining `0`, passed | Pass |

The source wheel was `hookObserved=rawObserved=windowObserved=mapped=queueAccepted=sent=155`, and the
destination wheel was also `155`. Capture activation/deactivation and focus restore were closed as
`11/11/11`, and API rejection and verification loss were both `0`. Therefore, there is no reason to
explain the intermittent symptoms of this run as loss of wheel queue or failure to restore focus.

## Interpretation limitations and subsequent decisions

`22-18=4` and `18-11=7` show that there are holes in the two sections of control handoff, but there is no
guarantee that each counter points to the same generation. `lastFailureComponent=peer-session` may also
have recorded the reader waking up due to connection close before the actual cause. This v14 aggregate
alone does not determine that one of the causes is not-ready drop, write outcome, grant apply, source
activation, or capture activation.

ADR 0024 and `agent-session/v15` separate boundary admission, request/grant/entry, source/capture
activation and read after local interrupt. The next run repeats the same round trip with the v15 clean
artifact and compares both `controlFlow`, `supervisor.firstFailure`, and `supervisor.failureCounts`. The
v15 implementation and CI do not retroactively change the hardware verdict in this document to pass.
