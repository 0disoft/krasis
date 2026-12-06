# Windows PIN dialog input test

This test verifies that the new input path actually works in Administrator PowerShell and the Windows
Security PIN window on laptop B. Autoupdate only delivers test files. Connecting PIN Window control
function has not been added yet.

1. Run `dist/workspace/g64/krasis.exe` from A and press **Device update**. If B is g60, the g61 transition
   bundle is sent first. You should also keep the `dist/workspace/g61` folder together. Verify that B's
   title and update status have changed to g61.
2. In A, press **Device update** one more time. Since B is g61, a bunch of g64 is sent. The g64 bundle
   ships with an experimental MSIX and a public certificate, but does not automatically install or entrust
   the certificate. To test in B, use the two files in the folder of the currently running Krasis.
3. On B, check the certificate thumbprint according to
   [Exam Package Information](../../experiments/brokered-input/README.md), trust the experimental public
   certificate, and then install MSIX. This local installation does not replace the update. Upon
   completion of the exam, remove the package and exam certificate.
4. Test the Administrator PowerShell and PIN windows on B's actual screen, respectively. **Do not enter a
   PIN.** API Verifies whether an escape or click was actually applied independently of the return code.

**PIN window input test** in the existing tray is a separate tool that tests the administrator privileges
`SendInput` path. The result codes below are specific to that original exam.

| result code | meaning |
| --- | --- |
| `dialog_dismissed_candidate` | After sending Esc, the PIN window disappears from the front. Need to check if it was actually closed |
| `dialog_still_open` | PIN window is in front even after sending Esc |
| `dialog_not_observed` | Failed to resolve target PIN window within 2 minutes |
| `desktop_unavailable_or_changed` | The input screen has changed or the screen cannot be confirmed |
| `foreground_identity_unknown` | Failed to check executable programs in front window |
| `other_foreground` | Another program window was in front at the end of the test |
| `no_foreground` | Front window not found |
| `escape_send_failed` | Failed to send Esc input |
| `not_elevated` | Doesn't run with administrator privileges |

This test runs as a separate, one-time process and does not start a fresh agent or connect A and B as
usual. Even if the window is closed, it doesn't mean that A's mouse and keyboard will actually work on B's
PIN window. That function must be implemented separately after confirming the test results.
