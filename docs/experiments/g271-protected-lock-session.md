# g271: Preserve the Protected Input connection across lock

## This evidence and changes

g270 In both diagnostic requests `490acaaf631036e5da5a92d09b620e32`, B recorded `lifecycle_session_lock`
in 2026-10-11 19:09:21 UTC, and `process_stopped` in 19:09:22. The next `process_started`/`CONNECTED` is
19:10:10, and `installed_input_lease_ready` is 19:10:18. The exact user operation time and whether the PIN
screen is reached are unconfirmed, and permanent failure is not determined based on this record. It is
confirmed that there was no process for approximately 48 seconds after locking.

g271 keeps the process on an active connection using verified protected inputs. Wait for the existing
runner's hook, input, lease, and transport to be organized, and then prepare to connect to the current
desktop again. Secure desktop uses the existing g270 receive-only path. The actual lock/PIN test success
and conversion delay are checked separately. Cleanup failures do not automatically restart. The service
approval policy before logging in is maintained.

## Already applied

revision `9d78c00b347fedf8740dd115e5ff72b46472440d`, generation `271`. A doctor: `healthy`,
`CONNECTED / B`, Protected Input `CONFIGURED`, UI · agent · installation agent version `MATCHED`. B
Update request `ab95e01963a312c1be8d786e8a204f3e` is `UPDATED`. After applying both diagnostic requests,
`56fb1dafd9a0885ffd4493851b39cb03` becomes `RECEIVED`; B installation receipt is 20:04:09 UTC, result `0`,
stage `complete`. B `installed_input_selected`, `CONNECTED` were recorded in the new agent, and
`ui_takeover_completed` and `launch_record_ready` were recorded in the UI.

Independent distribution SHA-256:

| File | SHA-256 |
| --- | --- |
| krasis.exe | 8d01b178188bd41f10a1748f860d94e4c95c17e307c3c4ee3d377c48522a0897 |
| krasis-agent.exe | 6d50033f08fe0cff69e0392db72c7d63fd7b4f35f13521c4f9667f0cc0c65f45 |
| krasis-cli.exe | 0b1dd102762fef2a8da952a1ea19d58a534fcdc3d0858c41c46e021a1862de6d |
| krasis-install.exe | 7af5559de07447310a33f5e36e1e4972c34211f6ac5f206990c96fcc27f53684 |

## B Codex Directive

Please proceed as read-only without calling the Computer Use·UI tool. Do not reinstall the automatically
applied g271 or repeat the approval before logging in. Check the above four independent hashes with
BUILD.json in the UI folder while running, and check `doctor --json`, `status --json` in the same folder
with CLI. If it is not CONNECTED with `healthy`·Version MATCHED·`PROTECTED / CONFIGURED`·A, the test will
not start and the current status will be reported. Do not change security settings, services, or
transactions.

Zerody directly locks B once, and then inputs A to open the PIN screen from the lock curtain. Please
report and record the lock time, whether or not the PIN screen is reached, A → B mouse movement/click/Esc,
whether or not there is a reconnection during the transition, and the approximate time. PIN Do not enter
or record any values. In case of failure, log in to device B and record whether and when it was recovered.
Don't do the reboot test yet.

After completing the test, notify A Codex of completion and receive both diagnoses via A CLI's
`diagnostics collect B --json`. There is no need to repeat the manual export from B. PIN Don't force
yourself to reproduce the transition over and over again, but compare the results from one shot first.

## Records to check

In the same B process run, check whether `lifecycle_session_lock` or `lifecycle_desktop_switch` is
followed by `protected_input_reconnecting`, `installed_source_receive_only`, `CONNECTED`, and then
`installed_input_lease_ready`. At this time, there should be no `process_stopped`. Also check if you are
ready to reconnect/capture after returning to default. If there is a cleanup failure or FAULTED, it is
preserved and not treated as a success. The route of manipulating A with B's local device in receive-only
is not supported, and is distinct from this A→B reception test.

Verification: agentlifecycle·residentagent·productlog test/vet passed, UI 79 tests, native frontend build,
update archive transfer test/bundle verification passed. Actual locking/PIN operation and rebooting tests
have not been performed. The changed design standard is ADR 0069.
