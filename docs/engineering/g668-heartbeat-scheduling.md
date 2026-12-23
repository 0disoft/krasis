# g668 heartbeat scheduling

The pulse loop still uses a 250 ms interval and a 2 s peer timeout in the
desktop agent. It keeps the authenticated connection's single semantic writer.
The lease proof and deadline are checked after admission. A delayed successful
pulse taking at least half an interval from its scheduled tick resets the next
tick to one full interval from completion. This discards a pending catch-up
tick. The independent lease watchdog, receive handling and TLS write deadlines
are unchanged.

An arriving pulse may pass the last waiting pointer motion once. A motion
that yielded cannot yield again. Control, key, wheel, button, cleanup and
already admitted operations keep their order. A split scaled move still runs
as one operation. Canceled waiters remove themselves or transfer an already
granted slot to the next waiter. Only contended admission creates queue nodes.
Source profile aggregation happens after the semantic operation so a busy
profile collector cannot retain the writer. A retired profile can ignore a
late diagnostic sample. No active TLS write is preempted.

## Repeat the measurements

Use the [loopback harness](g667-load-replay.md) from the repository root.

```sh
python3 scripts/test-load.py --compare g667 --seconds 3 --repeat 2 --case idle --case sender-build --case receiver-build --case sender-mixed --case receiver-mixed
python3 scripts/test-load.py --seconds 30 --repeat 1 --case sender-mixed --case receiver-mixed
```

The optional g667 reference is pinned to commit
`1092cd0b9fb073e1203abcf24585e6847f41e0f7`. A bare `--compare` still selects
g665. For each endpoint, `tick_p99_us` measures scheduled to actual tick,
`gate_p99_us` measures coordinator admission, and `write_p99_us` measures
the frame write. Each uses nearest rank. The percentiles are independent
and cannot be added. Check `ticks` before interpreting the tail. Short runs
with fewer than 100 ticks report the maximum as P99. A missing sample is -1.
The script reports the worst endpoint tick P99 across runs on standard error.

In 20 three-second trials on Linux both versions delivered all input. The
g668 receiver-mixed input P95 median was 30.855 ms against 28.957 ms for
g667. The sender-mixed values were 1.872 and 3.051 ms respectively. These
short runs show variation and do not establish a general latency improvement.

Each 30-second g668 follow-up delivered 15,001 moves and 600 key pairs
without interruption. These measures refer to the endpoint under load.

| Mixed load | Ticks | Tick P99 | Gate P99 | Write P99 | Input P95 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Sender | 120 | 29.287 ms | 14.551 ms | 12.101 ms | 2.972 ms |
| Receiver | 119 | 34.337 ms | 0.003 ms | 2.947 ms | 29.551 ms |

Both satisfied the 100 ms tick-lateness target on this host. A scheduled
tick can still wait for CPU and an admitted operation can still stall on
the operating system. Neither this test nor the priority rule guarantees
uninterrupted service during system suspension or network loss.
