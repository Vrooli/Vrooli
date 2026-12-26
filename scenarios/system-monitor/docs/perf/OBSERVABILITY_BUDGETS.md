# Collection Performance Budgets

These are initial operator budgets. Measurements are recorded from the latest
completed cycle and exposed by the self-metrics health payload.

| Budget | Standard host | Low-power host | Evidence |
|---|---:|---:|---|
| Cycle duration | <= 50% of collection interval | <= 50% of collection interval | `last_cycle_duration_ms`, `headroom_ok` |
| Native subprocess forks | bounded by collector contract | bounded by collector contract | `last_cycle_forks`, `collector_forks` |
| Process walk | one bounded walk per process cadence | one bounded walk per process cadence | `last_proc_sample_duration_ms` |
| History query | explicit repository limit | explicit repository limit | repository query tests |
| Retained in-memory samples | 1000 metric entries | 1000 metric entries | memory repository cap |

The scheduler records collector duration and fork counts. Slow persistence or
collector failures remain visible in cycle logs and state fields. A benchmark
or soak result must include host profile, collection interval, history window,
and storage mode before it can change these budgets.

## Offline SQLite service screening benchmark

`api/internal/services/monitor_cost_benchmark_test.go` provides a repeatable
synthetic workload for service and SQLite overhead:

```sh
cd scenarios/system-monitor/api
GOCACHE=/tmp/system-monitor-gocache GOTMPDIR=/tmp/system-monitor-gotmp \
  go test ./internal/services -run '^$' \
  -bench '^BenchmarkMonitorSQLiteWithReaders$' -benchtime=250ms -benchmem -count=5
```

Each profile seeds 4,320 synthetic CPU and memory collection cycles at the
configured 20-second cadence, covering one full daily report window, then
measures deterministic collection cycles against the retained SQLite window.
The 0, 2, and
4 viewer profiles issue concurrent history reads every fifth cycle; one
concurrent daily report read runs every tenth cycle. Both read paths are warmed
before timing. The injected collector and
static infrastructure provider keep the benchmark synthetic: it does not read
host telemetry, invoke the live service, send alerts, or qualify Linux,
macOS, or Windows. It is a screening comparison for repository/service cost,
not an end-to-end runtime budget. Record the exact source revision, Go version,
CPU/RAM, storage medium, OS/architecture, repeated output, and whether the
machine was otherwise idle. A real DTI9 baseline still requires the native
steady/low-power profiles, measured viewers and diagnostic, and retained-history
soak specified in the DTI9 brief; do not update the 50% cycle-headroom ceiling
from this fixture benchmark.

An earlier short-window CPU-only screening run (Go 1.26.0, Linux/amd64, AMD
Ryzen 9 7950X, shared worktree at `3d83e747656` with uncommitted changes)
returned five-run medians of 6.04 ms
per collection cycle with no history viewers, 19.89 ms with two viewers, and
33.79 ms with four viewers. Observed ranges were 5.78–6.26 ms, 19.61–23.32 ms,
and 31.43–39.72 ms respectively. The viewer profiles allocate about 3.18 MB
and 5.76 MB per measured operation. RAM and temporary-storage medium were not
recorded, and the source worktree was dirty. These are screening observations,
not a frozen baseline, calibrated noise margin, host capability result, or
budget change.

An intermediate 10-minute mixed CPU + memory run used 600 one-second cycles;
five 250ms repetitions returned medians of 7.07ms,
21.75ms, and 37.56ms per cycle with 0, 2, and 4 viewers. Ranges were
6.19–8.46ms, 20.90–25.04ms, and 35.63–42.16ms respectively. The profiles
allocated 0.84MB, 4.00MB, and 7.17MB per operation. Environment: Go 1.26.0,
Linux/amd64, AMD Ryzen 9 7950X, 60GiB RAM, `/tmp` on ext4/NVMe with 296GiB free,
source HEAD `3d83e747656` plus 2,299 reported worktree paths. Start load average
was 15.85 on 32 online CPUs, so this is not an idle-host or noise-calibrated
baseline. This short-window result is not directly comparable to the prior
CPU-only observations, and it did not populate a full daily report window.
The full-day repeated result below replaces it for report-window screening;
none of these runs makes a before/after gain claim. Native profiles and
retained-history soak remain required.

The full-day mixed CPU + memory workload was run with three 100ms repetitions
per viewer profile on the final range-clamped query. With 0, 2, and 4 viewers,
median cycle costs were 13.35ms, 21.44ms, and 28.99ms; ranges were
13.14–13.46ms, 20.84–27.26ms, and 28.21–40.62ms. Per-operation allocations
were about 1.34MB, 1.73MB, and 2.13MB. Each profile seeded 4,320 cycles at
20-second intervals (24 hours),
with two observations per cycle; after warmup, history readers queried a
10-minute/1-second-bucket window every fifth cycle and a daily report ran every
tenth cycle. Report history selects at most 1,000 time buckets, including the
host-memory summary. Environment: Go 1.26.0, Linux/amd64, AMD Ryzen 9 7950X,
60GiB RAM, `/tmp` on ext4/NVMe with 289GiB free, source HEAD `3d83e747656` plus
2,314 reported worktree paths. Completion load average was 18.46/21.66/19.96
on 32 online CPUs; the run is not an idle-host or noise-calibrated baseline.
This fixture does not establish a relative gain, native profile, or the 50%
cycle-headroom budget.

The same full-day screening workload was rerun on 2026-12-09 with three
100-operation repetitions per viewer profile (`-benchtime=100ms -benchmem
-count=3`). Median cycle costs were 13.03 ms with no viewers, 21.06 ms with
two viewers, and 28.24 ms with four viewers; observed ranges were 12.37–13.52
ms, 20.80–26.26 ms, and 25.38–29.07 ms. Median allocations were 1.34 MB,
1.74 MB, and 2.14 MB per operation respectively. Environment: Go 1.26.0,
Linux/amd64, AMD Ryzen 9 7950X 16-Core Processor, 32 online CPUs, 60 GiB RAM,
ext4 on `/dev/nvme0n1p2`; source HEAD `13acd72c1df` with 3,003 dirty paths.
Host load was not captured with the run, so these are noisy screening results,
not an idle-host baseline or a before/after gain. The run is synthetic and does
not sample native collectors, browser response time, or low-power hardware.
The full DTI9 workload and release gates remain open.

## Flow-metrics change evidence

The flow-metrics implementation adds in-process `/proc/vmstat`,
`/proc/buddyinfo`, and one `/proc/<pid>/status` read per sampled process; it
does not add subprocesses. Validation used the Linux host profile, a 10-second
collector interval, and the live process table. The captured pre-final-change
sample was cycle duration 864.025ms, process-sample duration 0.247ms, and zero
native subprocess forks. The rebuilt after-sample was 356.633ms, 0.016ms, and
zero forks respectively, with `headroom_ok=true`. The gate is unchanged: cycle
duration is at most 5 seconds and `last_cycle_forks` equals the baseline.

The same SQLite database provides a before/after storage check. Before the
flow-metrics rollout (2026-08-22 13:59 UTC), the mean `metric_data` row sizes
were 858 bytes for `memory`, 437 bytes for `pressure`, and 1,923 bytes for
`process`. After the rollout (2026-08-22 16:08 UTC), they were 1,485 bytes,
3,226 bytes, and 1,923 bytes respectively. The process row is unchanged
because its paging fields are stored in the bounded `process_samples` table;
the widened pressure and memory blobs remain bounded and are included in the
existing metrics retention scheduler.


## UI transfer screening · 2026-12-09

The local UI production build emitted a 456.17 KB main JavaScript chunk (130.44 KB gzip), a 391.13 KB detail chunk (114.83 KB gzip), and 130.82 KB CSS (21.54 KB gzip). Static responses now use Express's streaming compression middleware instead of a response wrapper that buffered full files and called synchronous `gzipSync`. The existing contract remains: GET only, successful responses, the same compressible content types, and a 1 KiB threshold. Focused API-base compression/template suites pass (48 tests), production TypeScript build passes, and `pnpm audit --prod` reports no known vulnerabilities. The package-wide type-check still has an unrelated error in the untracked `src/experience/trace.test.ts` fixture; it does not affect the production build.

A private three-repeat synthetic HTTP comparison was run at DTI9 `runs/api-base-streaming-gzip-20261210/`. Host contention made the repeats too noisy for a performance claim; retain it as harness setup only. Do not infer UI startup or low-power gains from this synthetic server result. Exact-build browser timing, native profiles, and the DTI5 capture/restart route remain held.
