# Measuring Tarazed performance

Measure the time until a usable result appears. Record the operation, dimensions, batch size, selected model, backend, device, worker settings and whether weights were already installed. Keep first download, cold load and warm execution separate.

## Budgets

| Work | Measurement and interpretation |
|---|---|
| Local crop, resize or conversion | Measure elapsed request time and verify the output bytes. Sub-second response is a target for small pictures. Large decodes, disk writes and review can dominate. |
| Queued operations | Separate submit latency, queue wait and run time. Submission can complete before acquisition or review. A pending job ID proves submission only. |
| Model choice | `GET /api/v1/evidence/{operation}` explains the choice and setup bytes. Estimated seconds use the median run plus queue time of up to 21 recent successful observations for the same owner, operation, model and tier. Zero means unknown. |
| Library | Compare first page, later pages, and search at the same catalog size and indexing state. Measure import recovery separately from query speed. |

## Current Measurements

`image-tools measures models --json` reports per-profile sample counts, p50 and p95 latency, peak memory and device. Filter with `--model MODEL_ID` and `--operation OPERATION`. `image-tools measures usage --json` reports successful use and the last recorded tier. Consult [observability](../operations/OBSERVABILITY.md) for job and host context.

A historical synthetic control on 2026-06-20 measured 46.2 ms per one-shot Python invocation and 4.3 ms per invocation on a warm JSONL worker. The [benchmark](../../api/internal/ai/warm_sidecar_test.go) simulates a 25 ms module import. It isolates process reuse and says nothing about model inference speed or quality.

```sh
cd scenarios/image-tools/api
go test ./internal/ai -run '^$' -bench BenchmarkWarmSidecarRunner_AmortizesModuleLoad -benchtime=10x -count=1
```

## Known Constraints

Local AI and analysis share the priority scheduler. `IMAGE_TOOLS_CPU_WORKERS` defaults to four local admission and execution slots. Resource claims still bound CPU, RAM, GPU and disk use. The network queue has a separate ceiling. A delayed start, a paused job or a capacity refusal can explain wait time even when CPU utilization looks low.

A [warm sidecar](../../api/internal/ai/warm_sidecar.go) can hold model memory during its 30-second idle window. Compare memory after release as well as during the job. Check [machine-specific support](../reference/platform-support.md) before predicting GPU execution or a CPU fallback.

## Regression Procedure

1. Run a fixed synthetic or approved workload with identical settings. Record outcome, sample count and hardware profile alongside times. Compare like-for-like successful runs. Report failures and refusals separately.
2. From `scenarios/image-tools`, use `make library-benchmark` for paging and search over 200,000 synthetic records. Use `make library-recovery` for interrupted import, backup and restoration of 30,000 files. Check temporary storage headroom first. See [library verification](../reference/library.md#storage-and-verification).
3. Run `make test` for correctness and retain the test report. Record a repeatable regression with its fixture, prior result and current measurement in [known issues](PROBLEMS.md).
