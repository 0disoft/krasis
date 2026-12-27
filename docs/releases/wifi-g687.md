## Krasis Wi-Fi Preview g687 · 0.16.0

- Device updates now show each computer's channel, installed version and
  running agent separately. Reconnection to the original peer is checked
  before reporting that both updates are complete.
- Review edge placement and switching conditions in the device list.
  Input diagnostics separate receive queue delay from handoff time.
  Timing under heavy mixed workloads still varies.
- Retry failed or expired file transfers for selected devices. Clipboard
  and workspace editors preserve long input for validation.
- A failed shortcut lookup no longer lets an empty editor overwrite saved
  assignments. Recovery hostname lookups can be retried in device details.
- The settings window stops polling monitor geometry when closed. Input
  frame reads reuse header storage without reusing queued payloads.

Ubuntu users on g678 or earlier should install the official 0.9.4 g679
bridge first. If the automatic updater missed the bridge, use the verified
official package. Intermediate builds g680 through g686 are not required.
