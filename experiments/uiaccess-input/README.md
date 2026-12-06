# UIAccess PIN Input Test

This test sample is run only on B. Check `CredentialUIBroker.exe` on the front and press and release Esc
only once without any network connection or Krasis session. PIN, does not read or record window text,
keystrokes, or screens. Do not judge success just because API returns and the window disappears; you must
check it directly on the B screen.

Even if I sent `VK_ESCAPE` and a scan code together in g97 and removed the additional input display value,
the PIN window did not close. This test maintains the input format, connects to the current input desktop
with `OpenInputDesktop` and `SetThreadDesktop` in an input-only thread without a window or hook, and sends
Esc once. Allow only regular user `Default` desktop. The results window will indicate whether the
connection was successful and whether the test thread was originally the same desktop. No input is sent
when opening the desktop, connecting, or checking the target fails.

g98 physical device The result is `escape_send_failed` (exit code 4), desktop connection successful, same
desktop as original, PIN window not closed. A desktop connection alone wasn't enough. To the current
source, I've added the number of Esc inputs accepted, the Win32 error numbers read immediately, and the
number of key release inputs accepted after a failure for the next comparison test. This instrumentation
is not present in existing g98 distributions. Do not view acceptance of error numbers 0 or API as evidence
of actual delivery success or specific blocking causes. There is no need to re-perform existing g98 tests.
The next step is the separate SYSTEM launch test of ADR 0062, it is not yet a product feature that
provides service installation and execution.

For Windows to grant UIAccess, the EXE must have a `uiAccess=true` manifest and a trusted code signature,
and must be installed under `Program Files`, which is writable only by administrators. Adding the
development signing certificate to B's truststore is **For testing purposes**, and product automatic
updates should not install it secretly. After testing, remove the certificate and EXE. If it is not signed
or does not meet the installation conditions, the program displays `uiaccess_unavailable` and does not
send any input.

Even if `dialog_dismissed_candidate` appears, check in B whether the actual PIN window is closed. If
`dialog_still_open`, this UIAccess/Input Desktop combination has failed. Retains the protective window
disconnect behavior of existing user-mode agents. This exam does not validate administrator PowerShell,
UAC Secure Desktop, login screens, or remote input during connections.

On your development PC, build with `scripts/build-uiaccess-input-probe.ps1` and sign the temporary
certificate with `scripts/sign-uiaccess-input-probe-test.ps1`. The g91~g94, g97, and g98 distributions
deliver six test files to the same folder as B's new `krasis.exe` when you update the device on a g90 or
later receiver. The g89 receiver must first update the g90 conversion version without the test file, and
then send the latest version. File Forwarding does not perform certificate trust registration or testing.
EXE SHA-256 of g98 is `015224b317e298c572d79d07e4ed813e85d9f4a36abbf462e8029062ee4c12da`, test certificate
fingerprint is `539774816405D2BC1861DAAEB9019829F7465B06`. Certificate expiration is 2026-10-07 06:41:52
UTC. Compare this value with the separately passed value from A before installation on B. The g97 test
does not include this desktop connection test. In B's administrator PowerShell, run
`install-test.ps1 -ArtifactDirectory <output folder> -ExpectedSHA256 <EXE hash independently verified on A> -ExpectedThumbprint <certificate thumbprint independently verified on A>`
in the new update folder. Do not determine the fingerprint solely by relying on `TEST-CERT-DETAILS.txt` in
the results folder. Close the administrator window and run
`C:\Program Files\KrasisUIAccessProbe\KrasisUIAccessProbe.exe` in the general explorer to test the PIN
window. While maintaining the results window, record the code, whether the desktop connection was
successful, and whether it was the same desktop as before. **Is the PIN window actually closed?** PIN
Close the window manually after checking the results. After the test, run
`remove-test.ps1 -Thumbprint <thumbprint from TEST-CERT-DETAILS.txt>` in B's administrator PowerShell to
remove the installation file and trust certificate. The two scripts check for a match to avoid touching
other versions of files or existing trust fingerprints.
