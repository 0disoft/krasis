# ADR 0071: Use successfully applied input to track peer progress

- Status: Accepted; g268, waiting for confirmation of actual use of both devices
- Decision date: 2026-10-11
- Related: ADR 0003, ADR 0005, ADR 0020; Expands the rule that used only heartbeat as the basis for
  survival

## Evidence

g267 In both diagnostics, B terminated twice due to heartbeat expiration and A recorded EOF. The last
frame received at the end of the second was about 66ms ago, but the last acknowledged heartbeat was about
2.09 seconds ago. In the first shutdown, a maximum of 1.86 seconds of dispatch was recorded. Cases where
the heartbeat is delayed after normal input of an ordered stream must be distinguished from no response.
There is no evidence that Enter or Paste is the direct cause.

## Decision

The input that has passed the current inbound session·epoch·correct next sequence and action verification
and successfully completed injection is peer progress. After acquiring the runtime owner, the existing
deadline is first checked based on the local time read. Update the watchdog snapshot that reads without
liveness and lock only after completion, but uses the time before the injection starts, not the injection
completion time. If injection fails, is canceled, or times out, the existing fail-safe cleanup is
maintained.

The lease is not renewed solely due to incorrect frame, sequence gap, past epoch/session, retired input
drain, raw byte reception, or successful transmission. Leases that have already expired are not revived by
input. The heartbeat period 250ms and peer timeout 2 seconds are maintained. The ordered stream, protocol
payload, and whether or not input values are collected do not change.

## OK

In the virtual clock, check whether the lease is maintained even if normal input continues for 5 seconds
without a heartbeat and expires 2 seconds after input stops. Invalid·stale·expired·failed inputs are not
updated and a new budget is not given from the point of completion even if the injection is slow. In the
peer read loop, it is verified that input before the delayed heartbeat is reflected as progress, and
expired input does not reach the adapter. The actual improvement of the two devices will be confirmed
separately.
