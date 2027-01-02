# Capture and reporting limits

## Budgets

The [capture handler](../../api/capture.go) limits live concurrency to 3 and serializes reads per host. It bounds the request to 50 seconds. HTTP requests use a 12-second timeout and browser observations run in parallel.

## Current Measurements

In the [database race test](../../api/internal/workspace/workspace_test.go), concurrent attempts to create the same key produced a single commit. All competing requests returned a revision conflict. This verifies serialization only. No production latency percentile is established.

## Known Constraints

The [source cache](../../api/internal/capture/report.go) holds documents for up to 30 minutes and evicts the oldest at capacity (32). The [importer](../../api/internal/results/report.go) caps rows per file at 10,000 and combined report size at 4 MiB. Use daily totals when page-level reporting exceeds the limit.

## Regression Procedure

Compare the same public target and viewport pair under the same network conditions. Record elapsed time, source size, browser availability and expired checks. Separate cached reads from forced refreshes.

## Cross-References

[Reporting limits](../guides/results.md) · [Monitoring](../operations/OBSERVABILITY.md)
