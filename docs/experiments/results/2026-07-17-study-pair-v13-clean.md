# 2026-07-17 S-A/S-B clean v13 multi round trip verification

- Judgment: `PARTIAL` — Input and return passed, source focus restoration failed 1 times.
- Overall Phase 0 Judgment: `IN_PROGRESS`
- Location: Study Cafe
- source: `S-B`, `connect`, `LEFT`
- destination: `S-A`, `listen`, `RIGHT`
- agent schema: `krasis.lab.agent-session/v13`
- crash guard schema: `krasis.lab.crash-guard/v1`
- build revision: `1a25f16b75ff3d6b5c76ca905e36810bdf7ebe24`
- build modified: `false`
- CI artifact ZIP SHA-256: `10852af643bf9ecccfcccec41e7f641cb6b5a52d8e74f9a4e65088bb9db9f233`

## Purpose and Execution

Using clean commit's CI artifact, the operation of entering S-A from S-B and returning to S-B was repeated
to check the touchpad wheel, pointer, button, keyboard, return hysteresis, and capture focus lifecycle.
The execution time was `45s`, heartbeat interval was `500ms`, and peer timeout was `3000ms`. The user
judged that the return did not occur the first time, but after passing 32px hysteresis, the user confirmed
that the return was operating normally, and after deleting the report, a new round-trip execution was
collected 12 times.

## Redacted result

| item | S-B source | S-A destination | Judgment |
| --- | ---: | ---: | --- |
| entry/return | boundary intent `12` | entry/return arm `12/12` | Pass |
| pointer move | `1080` | `1003` | Check operation |
| key down/up | `2/2` | `2/2` | match |
| button down/up | `9/9` | `9/9` | match |
| wheel | sent `57` | injected `57` | match |
| capture lifecycle | activation/deactivation `12/12` | Not applicable | balance |
| focus restore | restored `11`, failed `1` | Not applicable | Failure |
| injection failure | Not applicable | All four categories `0` | Pass |
| crash guard | remaining `0`, passed | remaining `0`, passed | Pass |

Among the source's hook observation `148`, the wheel received by the active queue was `57`, and the
remaining `91` was classified as an inactive section after return. Since it is `queueAccepted=sent=57` and
the destination wheel is also `57`, there is no evidence of wheel transfer loss in this run. The
destination recorded the entry and return arm `12` times each, so the round-trip border path also worked.

The direct cause of S-B report failure is `invalid_source_pipeline_evidence`. Capture
activation/deactivation was closed as `12/12`, but the focus result was restored `11` and failed `1`. The
source hook component was restarted once and the last failure component was `source-hook`. Since v13 does
not further divide the cause of failure, it is not possible to determine from this record alone whether it
is `SetForegroundWindow` rejection or a contention won by another foreground owner immediately after a
successful call.

## Follow-up decision

Do not clear failures by redoing them or downgrading them to warnings. `agent-session/v14` maintains the
existing `focusRestoreFailed` total and adds `focusRestoreApiRejected` and `focusRestoreVerificationLost`.
If the sum of the counters for both causes does not match the failure sum, the strict checker rejects the
report. Actual restoration failures will continue to cause source hook failure and session fail-closed
termination until the cause is identified.

In the next physical run, use the clean v14 artifact and repeat the handoff in both directions several
times to see which counter increases. Then make a separate ADR decision about whether verification races
alone can be treated as degraded product UX or should continue to terminate the session.
