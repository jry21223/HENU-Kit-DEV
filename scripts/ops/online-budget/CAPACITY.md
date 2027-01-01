# Message and node capacity evidence

This harness is an isolated measurement aid for issue #735. It does not connect to a
production broker, database, object store, node, or account. The numbers emitted by
`TestMessageAndNodeCapacityFixture` are deterministic fixture inputs, not deployment
telemetry; the `evidence_scope` field is intentionally included in the output to make
that boundary difficult to miss.

## Reproduce

From the repository root:

```sh
(cd scripts/ops/online-budget && go test -run 'Test(MessageAndNodeCapacityFixture|MessageCapacityRejectsAtBothStreamBounds|OneNodeCannotCatchUpAtArrivalRate)$' -v)
```

The test emits one `CAPACITY_EVIDENCE` JSON line. It models the current probe
contract: file storage, work-queue stream, 1,024 message limit, 2 MiB byte limit,
2,048-byte maximum message, `MaxAckPending=8`, and one-message pull batches. The
fixture uses 512-byte payloads, a 4-message/second arrival rate, 60 seconds offline,
and 3 messages/second per node. Those values are explicit scenario inputs, not
observations from a running service.

## Accounting and decision rules

- Retained messages are `min(MaxMsgs, floor(MaxBytes / message_bytes))`. The next
  message is rejected by `DiscardNew`; it must remain in the owning task/outbox
  record and must not be silently dropped.
- Offline capacity is `retained_messages / arrival_rate`. A real decision must
  substitute the measured peak arrival rate and the selected message size.
- Catch-up assumes a steady arrival rate. With `n` nodes and measured per-node
  service rate `r`, catch-up is bounded only when `n*r > arrival_rate`; otherwise
  backlog grows. Bounded catch-up time is
  `backlog / (n*r - arrival_rate)`.
- Node concurrency is `nodes * MaxAckPending`; this is a broker delivery bound, not
  a claim that CPU, memory, or disk can sustain that concurrency.
- Payload network bytes and retained disk bytes count encoded payload bytes only.
  Protocol framing, replication, WAL, filesystem overhead, and object copies must
  be added from the corresponding isolated measurement before approving a trial.

## Required evidence before any expansion

The existing online-budget run emits `BUDGET` rows for the no-work and full
materials-workload windows. For each row, retain p50/p95/p99 latency, errors and
timeouts, process RSS (including descendants), CPU, PostgreSQL block I/O, measured
wire bytes, minimum free disk, restart count, and recovery time. Compare those rows
with the capacity JSON line and record the fixture inputs used. A missing metric is
unknown, not zero.

The stop conditions are: any online request error/timeout, p99 above the frozen
limit, restart, less than 4 GiB free in the test directory, RSS or CPU above the
frozen reserve, or recovery over one second. If a stream is full, if task storage
is over budget, or if measured catch-up cannot exceed arrival, stop admitting work;
keep pending work durable and do not enable same-host execution automatically.
