# g267: Retest the pre-sign-in connection after reboot

In the g266 boot test, A's input did not work on B's login screen. A record is RECONNECTING after reboot
and the input channel could not be reconnected. The actual determination of the B boot service is not in
the g266 diagnosis, so the cause is not confirmed. g267 also recognizes WTSConnected physical consoles as
startup targets after verifying an empty user, and leaves the service decision in a protected fixed file
and loginRuntime in support.

## B Codex: Check once before rebooting

1. Check BUILD.json generation 267 and revision `2b8e7358b37e34f9717d81d3ee5eec4af8cda610` in the current
   krasis.exe execution folder. Next compare the actual four EXEs with the standalone SHA-256 and
   SHA256SUMS.txt.

| File | SHA-256 |
| --- | --- |
| krasis.exe | cc49a448ac92139fb2603ffca64291b88f612424241b2aab6af7c448205c46b3 |
| krasis-agent.exe | 6cc36d9e84210398f638c51e40ca4447f76e4ca9b4dcc6d161dd8dad3525f405 |
| krasis-cli.exe | 6dabdce2d992d0670ab4d9528b2f830d89850c7a8eb67489562c3b2e8d3a6a60 |
| krasis-install.exe | 83cf3efbe914873411f86622d1e2302f596fde4b4f055e58f7e9b203d1e10c8f |

2. Use doctor --json and status --json in the same folder CLI to check UI·agent·installation agent g267
   matches, healthy, A, CONNECTED, PROTECTED, and service Running/Automatic. Just check that the existing
   LOGIN-GRANT.json does not have v2·alias A·expiresAt and that there is no pending.
   SID·Certificate·Key·Fingerprint is not printed.
3. Only reads startedAt·time·service·console·grant·lastWorker·lastFailure of
   `%ProgramFiles%\Krasis\LOGIN-RUNTIME.json`. In B, which is currently logged in, USER_SESSION is normal
   and lastWorker NONE is also normal before the boot test. If the file does not exist or cannot be read,
   it is reported as unconfirmed. This file is a historical service decision and is not evidence of
   real-time connection status or actual input success.
4. Re-approval, repeat installation, manually start service, delete files, and report results without
   changing ACL. Do not use automatic reboot or Computer Use·UI tool.

## Zerody: The Real Test

Leave A on and only reboot B. Wait a moment on B's login screen and check A's mouse movement, clicks, and
keyboard response. The PIN value is not recorded or transmitted. It tells you success/failure and the test
time. If it fails, log in directly to device B to restore the connection.

## B Codex: Post-exam diagnosis

1. When ZeroD checks the actual A input result on the B login screen and then logs in to B, doctor/status
   and LOGIN-RUNTIME.json are read again. Check whether startedAt of this boot is different from the
   service start time before the test. If there is a last failure, only the time·stage·Win32 number and
   known are reported. Previous installation receipts or approval successes are not treated as successes
   for this entry.
2. Run diagnostics send A --json with the same g267 CLI and check SENT in diagnostics status --json.
   Verify that the loginRuntime of the new support matches the fixed file. loginRuntimeIncomplete or
   absence is reported as unconfirmed.
3. Answer by distinguishing between reactions before actual login, B manual intervention, boot service
   determination, final connection, and diagnostic transmission results. Even if it fails, do not repeat
   reboot, installation, and approval.
