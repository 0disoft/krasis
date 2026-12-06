# g268: Verify a regular connection and retest pre-sign-in behavior

In g267, B's heartbeat expiration was recorded twice. g268 also reflects the current inbound input that
has completed normal verification and injection as a survival confirmation. Actual improvement is yet to
be confirmed. Service modifications before g267 login and v2 approval without expiration are maintained.

## B Codex Directive

Hold off on rebooting the existing g267 directive and check the normal connectivity of g268 first.
BUILD.json in the current UI executable folder must be generation 268, revision
`8a82863f23e6e5d96eab45eaff9242b81233f73a`. Please match your EXE and SHA256SUMS.txt with the following
independent hashes:

| File | SHA-256 |
| --- | --- |
| krasis.exe | 0eb248b72472b85cde1388a0cf8be0fb19a3ef9d1f129e8910d60b0f5329db20 |
| krasis-agent.exe | be494fb67ce90cdfa18d9632cf57d6819ff1e4651d33f5671c4ed4adf451d71d |
| krasis-cli.exe | 2e291febcded315743f1451dfb3a6b3c89417616dfe8da3a6c81205d646796c9 |
| krasis-install.exe | a141535b27657f530bc3f49a465086176592dffd91c1c83b73990ee1e0ed3a03 |

Please check g268 UI·agent·Protected Input match, healthy, PROTECTED, A and CONNECTED with
`doctor --json`, `status --json` in the same folder CLI. If there is a discrepancy, please report only the
results and new diagnostics instead of reinstalling or re-approving.

ZeroD goes back and forth with A's mouse several times, uses a short text paste and enter, and then checks
to see if there is an actual disconnection. It does not call the Computer Use·UI tool. After that, please
check the SENT in `diagnostics send A --json` and `diagnostics status --json`. It reports actual operation
observations and CLI current connection status separately.

After completing the general connection test, the pre-login test continues only when ZeroD directly
reboots B once. Use the pre- and post-boot service LOGIN-RUNTIME.json reading and diagnosis procedures of
the existing `g267-prelogin-reboot.md`, but replace the version/hash with the g268 standard above. v2
approvals will not be recreated. It does not automatically reboot, manually start services, delete files,
or change security settings. PIN values and input contents are not recorded.
