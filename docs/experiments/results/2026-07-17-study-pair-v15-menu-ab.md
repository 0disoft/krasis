# 2026-07-17 S-A/S-B v15 local context menu A/B

- Verdict: `REPRODUCED` — gram13 local context menu definitively blocks source capture activation
- Overall Phase 0 Judgment: `IN_PROGRESS`
- Location: Study Cafe
- source: `S-B`, `connect`, `LEFT`
- destination: `S-A`, `listen`, `RIGHT`
- agent schema: `krasis.lab.agent-session/v15`
- build revision: `1a25f16b75ff3d6b5c76ca905e36810bdf7ebe24`
- build modified: `true`

## Control conditions

I ran two separate runs on the same machine deployment and v15 modified build. The first run took 14 round
trips without opening the gram13 local menu. The second execution attempted to enter the boundary 8 with
the context menu open in gram13. Since the mouse connected to HP15 was lightly touched at the beginning of
the baseline, the number of pointers itself is not used to compare performance, but only the
success/failure of the control handoff step is compared.

## A/B Results

| step | no menu | gram13 menu opens |
| --- | ---: | ---: |
| S-B boundary queued/admitted | `14/14` | `8/8` |
| S-B request/grant/apply/source activation | `14/14/14/14` | `8/8/8/8` |
| S-B capture attempted/succeeded/failed | `14/14/0` | `8/0/8` |
| S-B revoke received | `14` | `0` |
| S-A entry committed | `14` | `8` |
| S-A injected input | pointer `762` | `0` |
| S-A revoke write | `14` | `0` |
| guard | clean both sides | clean both sides |

Execution without menu was capture activation/deactivation, focus restore was `14/14/14`, and capture
failure was 0. There was only one source failure distribution for menu-open execution,
`source-capture/capture-activate/activation_failed=8`. The destination left remote EOF 7 and peer-liveness
component failure 1, but this is the result after the source closed the connection due to activation
failure.

## Conclusions and Limitations

`14/14` vs. `0/8` directly blames local Windows menu loop rather than intermittent Wi-Fi or boundary
detector. The existing representative `failureCode=insufficient_liveness_evidence` was a symptom of 2, in
which the heartbeat sample was lost because the session was repeatedly terminated before capture.

v16 adds `GetGUIThreadInfo` menu admission guard and `blockedLocalMenu` evidence before request. These
results are not proof of physical device passage of the v16 implementation. When opening the menu in clean
v16 build, you must check S-B request 0 and S-A entry 0. Additionally, contention with menu opening
immediately after a query and failure of capture activation other than menu remain until two-phase
handoff.
