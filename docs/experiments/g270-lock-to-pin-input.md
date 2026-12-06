# g270: Test input from the lock screen to the PIN dialog

This boot of g269 B was `USER_SESSION` even before entering PIN. `fault_source_pointer_snapshot_failed`
and `lifecycle_desktop_switch` were recorded in the general agent. Service failure at `start / launch` is
recorded immediately after booting, and is not interpreted as termination of the login worker at the
moment of switching to PIN.

The g270 allows a certified installed input worker to follow the active Default/Winlogon. In the secure
desktop, local capture of the general agent is stopped and remote reception is maintained. Since the
existing DesktopSwitch restart path is maintained, immediate uninterrupted input is not yet confirmed.

## Delivered to B Codex

Please perform the tasks below without calling the Computer Use·UI tool. ZeroD logs in directly to B and
executes it. Rebooting does not occur automatically.

1. Run UI to compare generation `270`, revision `d66432096e647b71df07118fa349771c85bb0a13` and independent
   SHA-256 in folder BUILD.json. Completion of delivery alone does not treat execution of a new version or
   update of Protected Input as a success.

| File | SHA-256 |
| --- | --- |
| krasis.exe | 2ffc21f7d4121749fd74ab8b5a98a41dad7dff194d9c812e7cbfd90b67e6e028 |
| krasis-agent.exe | 3fc5bd1f1470a86e3439e1098fbd8a25ca84a6270bfa3a2fca23c1be7f8563b4 |
| krasis-cli.exe | 719f9925e97a8f53d63d81206db061128a7f4e27255c95cac3824cfc46959134 |
| krasis-install.exe | c4c5ae0dc41bedb8a016f360f26c51ea0c3d514ef7aeb378aba7cc969fdd21b5 |

2. Check `doctor --json` and `status --json` in the same folder CLI. If the installed agent revision is
   different, terminate the management app/agent normally and run `krasis-install.exe --install` in the
   same folder only once with administrator confirmation. If a safe shutdown/installation result is not
   obtained, it will be reported without retrying. Manual service start, transaction deletion, security
   setting change, and grant re-approval are not performed.
3. This execution time of installation receipt·result `0`·stage `complete`, confirm the actual hash match
   of the fixed installation agent. Run the UI independently as `krasis.exe --installed`. Check A and
   CONNECTED for versions MATCHED·PROTECTED/CONFIGURED and `status --json` of `doctor --json`. Existing v2
   grants without expiration will be maintained.
4. Only preserves startedAt·time·console·lastWorker of `%ProgramFiles%/Krasis/LOGIN-RUNTIME.json` and
   stage/reason/secured numbers of lastFailure.

## Zerody test

First, lock B directly, then press the key on A to open the PIN screen. If there is a short reconnection,
it distinguishes between the time and whether you can move, click, or escape after that. On the PIN
screen, check A→B movement, A keyboard Esc, and A→B→A round trip. Do not enter or record the value PIN.
Only after success, directly reboot B once to confirm the same step transition.

If input fails, wait for the screen to return to the lock curtain or log in directly from B to recover. Do
not repeat reboot/installation.

## After exam

Receive both diagnoses at once with A's CLI `diagnostics collect B --json`. If the request is PENDING, it
uses `diagnostics wait B ID --timeout 45s --json` as the return ID and does not resend the same request.
No need to manually save twice in B. Compare the latest build of `installed_source_receive_only`, source
pointer snapshot, desktop switch, lease prepare/failure history, and corresponding test times.

In receive-only, no local source capture of B is performed. The path to controlling A with the B touchpad
and handling the secure desktop cursor afterimage are separate acceptance items and are not tied to
success in this test.
