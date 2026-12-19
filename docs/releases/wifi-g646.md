## Krasis Wi-Fi Preview g646

### Switch devices and check input

- Review a paired device's available actions and compatibility in the device list. Preview display placement before applying a layout change.
- Cancel a pending input switch with Ctrl+Alt+Home. Refreshing status now preserves a pending return to the previous device.
- Use Diagnostics → Input check to test pointer movement, clicks, scrolling and key repeat. Handoff timings help identify which part of a switch took the longest.

### Send files and reuse clipboard items

- Select two to four paired recipients for a file delivery. Krasis contacts one at a time and tracks approvals and results separately. Folders still go to one recipient at a time.
- File transfers temporarily reduce acceleration after a slow input handoff. Queue recovery now respects saved completion receipts after a restart.
- Opt in to recent clipboard history for the current session, with images enabled separately. History starts off at each launch. Save items to the shelf to keep them across restarts.
- Large shelf images use less memory during receipt. Windows bitmap conversion on Ubuntu now combines row reversal and color conversion.

### Updates and compatibility

Device Updates shows local update attempts and reconnection results. The desktop shares status reads and polls less often when hidden. Existing pairings carry over.

Windows x64 and Ubuntu amd64 receive g646 through their automatic update channels. For a manual install, verify the Windows ZIP or Ubuntu DEB against `SHA256SUMS.txt`.

Before downgrading a sender to a version older than g644, finish any multi-recipient delivery and replace it with a single-recipient queue. Older senders cannot read multi-recipient queues.
