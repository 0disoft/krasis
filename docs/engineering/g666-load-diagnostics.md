# g666 connection load diagnostics

Use **Save diagnostics** on a connected pair. If the pair remains disconnected,
collect both local reports. In each report find the first
`session_end_detail` with `trigger=true` for the connection and the matching
`runtime_gc_trail`. Match the shared TLS diagnostic digest in `connection`.
Within one agent run, match `triggerObservedAt` to the termination's
`observedAt`. The trail freezes the digest before asynchronous logging.
Subsequent component failures may be cleanup effects. Compare relative times
on the two machines. Their monotonic origins differ and wall clocks may drift.

## Reading the evidence

The optional `gcTrail.load` array holds windows overlapping the 30 seconds
before the first termination notification. Each window lasts about one second.
The first may straddle the cutoff and the last may be partial. A new connection
starts empty. Sampling delays widen windows. Subtract `triggerMicros` from
`endMicros` for a local time offset. The separate 64 detailed GC windows can
include a post-notification sample. The existing one-slot notification queue,
eight failure trails per runner and log rotation limits still apply.

- `tickLateMaxUs` measures scheduled heartbeat tick to execution.
  `sendWaitMaxUs` covers coordinator acquisition. `writeMaxUs` covers the
  actual write. `receiveMaxUs` covers local heartbeat handling. These times
  do not measure network RTT. See `heartbeat` for a pending operation.
  `sent` and `received` count successful writes and receive observations.
  Inactive input leases need not send pulses.
- `queuePeak` counts occupied receive FIFO entries after pushes, including
  control frames and merged movement runs. `queueWaitMaxUs` measures the
  oldest frame of each dequeued entry. `inputDispatchMaxUs` and
  `injectionMaxUs` measure completed local processing. Zero may mean no
  completed operation. Atomic counters near a boundary are approximate.
- `gcPeakBucket` and `runnablePeakBucket` record the largest observed GC
  pause and scheduler delay histogram groups. Groups 1 through 5 use upper
  bounds 100 µs, 1 ms, 10 ms, 100 ms and 1 s. Group 6 is higher. Zero
  indicates no observation. Refer to the detailed windows for availability.
- `host` samples run independently every second. Use `atMicros` to identify
  repeated samples and check each known flag. CPU is busy percentage.
  Linux memory usage uses MemAvailable and Windows uses GlobalMemoryStatusEx.
  This measures occupancy, which alone cannot establish memory starvation.
  Disk means are microseconds per completed read/write on Linux physical
  devices and PDH PhysicalDisk total seconds/transfer converted to µs on
  Windows. Missing counters are unknown. Samples older than two seconds
  are omitted. No device names, key values, paths or clipboard data are added.

## Interpreting loadSignal

Cancellation yields `canceled`. Explicit queue timeout, native hook/injection
failure and socket error yield `input_backlog`, `native_input` and
`network_error` respectively. Otherwise a window ending within the final
peer timeout with tick lateness of at least one pulse interval yields
`local_tick_late`. If CPU also measured at least 90% in that window it yields
`cpu_busy_tick_late`. These labels describe observations. A heartbeat timeout
alone yields `unknown`. Check both devices before attributing a root cause.

This change leaves deadlines, input authority and retry policies unchanged.
Earlier readers can ignore the optional fields. Reverting the diagnostic
change requires no settings or data migration.
