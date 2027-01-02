# Atlas world qualification

**Scope.** Measurements of the local world service, proposal storage and Plan interaction on 31 December 2026, Eastern time. The [performance contract](PERFORMANCE.md) remains the acceptance standard. These runs establish bounded operations on the measured cohorts. End-to-end product acceptance still requires the joined owner and Test Genie evidence, including effectful recovery.

**Evidence.** The Compass run stores the cohort inputs, source and binary hashes, raw trials and failures under `~/.vrooli/research/topics/atlas/runs/compass/workspace-qualification/`. Each profile contains a `manifest.json`, one JSONL trace per process, process logs, resource usage and `latencies.json`. The source tree was under active development. Use the measured file hashes as well as the Git revision when comparing builds. Browser experiments used the served build and, for the constrained tests, a copy of the built UI with a hash inventory. Later changes to seeds and validation require a new run for release certification.

## Service workload

Three independently started Go processes per profile each measured 100 cold and 100 warm iterations per operation. A concurrent iteration collected four neighborhood requests, one background history read and one foreground proposal mutation. The concurrent query cells therefore have 400 samples per process and cache state. Cold trials reopen SQLite and HTTP idle connections where applicable. Kernel caches remain warm. Each process starts with a new file-backed database. Connect measurements include real loopback HTTP and protobuf JSON encoding. The byte counter for a returned page uses the protobuf message size. Proposal service timings use direct Go calls.

The host ran Linux on a Ryzen 9 7950X with an ext4 NVMe volume and Go 1.26.0. Linux user scopes and CPU affinity limited the standard service workload to four CPUs and 8 GiB. The constrained service used two CPUs and a 1 GiB cgroup ceiling. The larger physical host was shared with other jobs. Scopes approximate the stated resource bounds and cannot reproduce a dedicated 4 GiB machine.

| Profile | Measured fixture |
| --- | --- |
| Repository | Scenario Dependency Analyzer snapshot at 23:43:51 UTC. 159 nodes, 390 edges, 2,177 observations across 1,222 source paths. The source reported 14 extraction errors. This is partial dependency evidence. The replay preserved the directions and stored the observations on links. |
| Large | 10,000 placements and 100,000 connections. Each placement has ten inbound links. The world retained 111 revisions and one proposal held 200 artifacts totaling 64 MiB. |
| Skew | Same totals. One target has 5,000 inbound links, 4,990 have nine and 5,009 have ten. All 5,000 keys were recovered once each across ten 500-record pages. |
| Constrained | Same skew fixture and digest with the smaller CPU and memory limits. |

Each entry below is the **largest** nearest-rank percentile among the three runs, in milliseconds. The cells cover a first page of roots, literal searches for sampled IDs, pinned record reads, inbound links and the concurrent readers. They exclude unrestricted scans, broad searches and whole-world rendering.

| Profile | Cold roots p95 | Warm search p50 / p95 / p99 | Warm four-reader links p50 / p95 / p99 | Peak service RSS |
| --- | ---: | ---: | ---: | ---: |
| Repository | 5.41 | 1.85 / 4.77 / 8.88 | 2.24 / 4.93 / 5.54 | 53.93 MiB |
| Large | 3.04 | 5.98 / 11.94 / 16.48 | 4.56 / 7.74 / 10.23 | 308.43 MiB |
| Skew | 4.72 | 8.03 / 59.85 / 143.78 | 8.56 / 16.83 / 47.58 | 314.78 MiB |
| Constrained | 3.92 | 12.69 / 45.73 / 126.40 | 12.09 / 25.40 / 64.50 | 313.96 MiB |

No recorded service trial failed. The bounded warm query cells stayed under the 250 ms p95 and 750 ms p99 limits. Tail latency can still matter when several tasks compete. A cold concurrent request on the skew cohort took 1.204 seconds. Counts, p50, p95, p99 and maximum for all cells remain in the per-profile files.

## Failure and proposal boundaries

The degraded profile replayed the same repository graph through the source adapter. The injected 250 ms delay yielded 256.19 ms cold and 254.90 ms warm p95 including the delay. An outage had to remain visible. With 16 requests admitted, the seventeenth returned resource exhausted in at most 46.85 ms. Cancellation while blocked on the only database connection was acknowledged in at most 0.20 ms. These tests cover refusal and queued local reads. A canceled owner dispatch requires independent reconciliation.

The proposal fixture used 200 distinct text additions totaling 64 MiB, one exactly 2 MiB. Each process created 200 separate drafts with the same payloads, verified every byte through revision- and digest-bound chunk reads and checked that unique retained content stayed at 64 MiB. New revisions with different content consume additional capacity.

| Direct operation | Cold p50 / p95 / p99, ms | Warm p50 / p95 / p99, ms |
| --- | ---: | ---: |
| Create proposal | 795 / 1,310 / 1,619 | 687 / 838 / 1,011 |
| Verify added text against its empty base | 1,065 / 1,367 / 1,383 | 936 / 1,331 / 1,379 |

The slowest cold creation took 4.27 seconds. These timings cover creating and reading separate proposals. Rendering a large line diff, revising a populated base, applying owner changes and recovering multi-owner effects remain separate measurements.

## Browser and scale

The browser flow combined the real served UI, an isolated Connect handler and the built CLI. It forked Learning systems, edited and reloaded a tile, committed from the CLI, replayed the same request, observed a 409 conflict on a stale browser edit, inspected both changed records at phone width and recovered revision 1 into another independent world. The original world stayed at revision 1. See `browser/receipt.json`, `browser/flow.log` and `browser/history-mobile.png`.

Chrome 158 ran in two-CPU, 4 GiB scopes at 390 × 844 and 1366 × 768. The `browser/viewport` traces contain 100 trusted Enter selections per viewport and world in each of three Chrome processes. Latency runs from the keyboard timestamp through two animation frames and requires a changed selection. Across Learning systems and Repository ontology, the worst warm p95 was 62.4 ms, the longest observed foreground task was 123 ms and the largest sampled heap was 23.7 MiB. The separate generated Scale study reached 75.5 ms p95 with one 289 ms task. That task exceeds the 200 ms budget. The study is stress evidence only.

The first physical 110,000-record browser load exposed a 4.23–5.27 second wait for all pages. The progressive view now reads children at the same pinned revision while the full load continues. Against the real served build, a selectable root appeared in 452 ms on desktop and 427 ms on mobile in a follow-up trial. Selection survived the transition to the full map after 6.17 and 4.22 seconds respectively. See `browser/stream/progressive`. The repeated constrained experiments store raw first-view and selection timings in `browser/firstview/measured` and `browser/keyboard-skew/measured`. They isolate the built frontend and the file-backed API together in a two-CPU, 4 GiB scope with an empty inventory response. First view means a visible actionable root after two animation frames. A cold trial starts a new browser context. Warm navigation reuses one page. Full completion and first useful interaction have different costs.

In the first series a desktop startup task reached 391 ms, above the foreground task budget. A browser process ended before the last desktop cell. The first retry also lost a browser process. All samples remain in the evidence folder. A new series in `browser/firstview/confirmed` completed three independent processes of 100 trials per cell. Worst cold first-view p95 was 214.6 ms on mobile and 205.1 ms on desktop. Warm p95 reached 100.5 ms and 100.0 ms. The largest sampled browser heap was 210.73 MiB. The full-load keyboard exercise reached 40.2 ms and 35.7 ms p95. Each result concerns a specific build and task. The earlier stall is still a risk under contention.

In three separate storage stress runs, 200,000 applications were written in 200 commits over 47.48–50.56 seconds. Four readers each checked 100 consecutive pages against their pinned revision while a writer added another application. Worst per-process p95 was 20.96 ms, p99 was 84.38 ms and one outlier reached 2.16 seconds. The `stress-200k.log` results and the real 210,220-record browser runs are stress tests. They do not establish a supported fleet size.

## Deployment and rollback

An isolated SQLite snapshot supplied all eight historical tables. The source had 233 capabilities and 244 typed edges. The other six tables were empty. The test rebuilt a legacy-only copy, backed it up, installed the current schemas and starter worlds, added a revision, reopened the upgraded store read-only, rejected an attempted write, restored the old snapshot separately, then resumed the newer copy and replayed the committed revision. SQLite integrity checks, all legacy row digests and ontology and planning reader digests matched throughout. See `rollback-final.json`. A separate synthetic test exercises nonempty fulfillments, exclusions and planned protocol text. This rehearsal exercised data compatibility and read-only fallback using the existing readers. It did not replace the running scenario or write to the live database.

## Reproduce

From the scenario root on Linux, use Python 3, Go, systemd user scopes, taskset and GNU time. Use a new directory because raw runs are never overwritten. Supply a previously captured SDA JSON file to compare the same repository cohort. A fresh snapshot produces a new cohort.

```bash
results=$(mktemp -d)
scenario-dependency-analyzer graph actual --json > "$results/sda.json"
python3 test/qualify-world.py repository large skew constrained degraded proposal \
  --output "$results" --sda "$results/sda.json" --runs 3 --trials 100
(
  cd api
  go test -race ./internal/atlas ./handlers/atlas ./internal/review ./internal/modules
  for trial in 1 2 3
  do
    systemd-run --user --quiet --scope -p CPUQuota=400% -p MemoryMax=8G \
      taskset -c 14-17 go test ./internal/atlas -run '^$' \
      -bench AtlasIndexedWorld -benchtime=1x -count=1 -v
  done
)
(cd cli && go test -race ./domains/atlas ./domains .)
```

Use an absolute path to a coherent, private SQLite backup for the rehearsal. Its working copies live in the test temporary directory. The result records aggregate digests and counts.

```bash
(
  cd api
  ATLAS_RESTORE_SOURCE="$backup" ATLAS_RESULTS="$results/rollback.json" \
    go test -tags atlas_qualification ./handlers/atlas \
      -run '^TestWorldDeploymentAndRollback$' -count=1 -v
)
```

The browser directory in the evidence folder retains the Playwright scripts, isolated Go test overlays, source checksums, screenshots and run logs. Repeating those tests requires the same Chrome binary, Python Playwright and a built UI. Use a fresh output name in the preserved run scripts. The scenario-owned service tests above do not depend on the browser harness.
