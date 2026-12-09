# First image paste and input response

Use an Ubuntu Wayland desktop and a Windows desktop with a saved Krasis pairing. Keep the same browser and display settings when comparing builds. Record both running agent versions and the date. Use synthetic images only.

1. Open [clipboard-acceptance.html](../../scripts/clipboard-acceptance.html) as a local file on both PCs. Select the current PC in each copy of the page. The two 3840 × 2160 images have different markers.
2. Confirm that input and clipboard sharing are enabled for the saved pairing. The update dialog reports the running agents and saved reconnect separately. Record any desktop prompt and its outcome.
3. On the receiving PC, select **Measure baseline**. Hold Right Arrow for two seconds and wait for the baseline result to appear. Use the same keyboard and input path during the measured paste.
4. On the sending PC, right-click the synthetic image and choose **Copy Image**. On the receiver, focus the test box, press **Ctrl+V once**, and immediately hold Right Arrow for two seconds. Use Krasis to cross the screen boundary if testing forwarded input. Record whether the workspace showed access, sending or local paste readiness before the actual paste.
5. Record the first result even if it failed. `matched` requires a real paste event, a decoded image shown in the page, the expected dimensions, and the four pixel markers from the other PC. A second paste in the same page cannot replace the result. Wait for the timing sample and repeat in the opposite direction. Reload before a new trial. Preserve the first attempt for each build and direction, including failures.

Record `shortcutToPasteMs`, `pasteToVisibleMs`, and `keyDispatchP95Ms` for the baseline and paste periods, together with the key event counts and `frameGapP95Ms`. An empty sample is unmeasured. Key dispatch covers the browser event timestamp to its handler. Frame gaps include browser and compositor scheduling. These measurements do not represent physical input-to-display or network latency. A comparison should use several trials with the same setup and report the spread as well as the first result. The page does not send any data. Its result contains timings and outcome codes, without typed characters or image contents.

Also verify the recovery status explicitly. A receiving PC may report **Image ready to paste on this PC** only after the native clipboard acknowledges the image. A send receipt verifies transfer completion. If Ubuntu loses its clipboard portal session, the obsolete local receipt should clear, and a prompt timeout on Ubuntu should direct the user to request permission again there. The saved pairing and input permission flow keep their existing behavior.

For a repeatable Linux conversion baseline on the same machine, run `go test ./internal/linuxclipboard -run '^$' -bench BenchmarkPrepareIncomingDIB -benchmem -count 5`. Record `ns/op` and `B/op` separately from the browser measurements.
