# Runbook — Search Hub

This document records operator procedures for running, diagnosing,
recovering, and maintaining the scenario.


Use this document to answer:

- How do I start, stop, and inspect the scenario?
- What checks should I run during an incident?
- How do I back up or restore state?
- Where should operational issues be recorded?

## Start / Stop / Status

Use lifecycle-managed commands from the scenario directory:

```bash
make setup
make start
make status
make logs
make stop
make test
```

Do not start API/UI binaries directly. The lifecycle owns process
naming, ports, health checks, and logs.

## Compare recorded search traffic

Run `search-hub insights --window 15m` to separate automatic queries,
explicit scopes, exhaustive searches, evaluations and recovery probes.
Each line groups calls by the number of selected providers. A registry
answer can have zero selected providers. Older observations can have an
unknown mode. Counts cover recorded searches only.

For machine-readable results, run `search-hub insights --window 15m --json`.
Read `routing_buckets` and check each bucket's `sample_sufficient` before
using its latency fields. The threshold is `minimum_sample_count`.
Absent protobuf defaults mean false or zero. With too few samples, widen
the window. A server predating this breakdown may omit it entirely.

Compare p95 within the same mode and fan-out range. The classifier, resolver,
fan-out and rerank p95 values describe separate distributions. Calls that
skipped a stage contribute zero. Adding the percentiles cannot recover a
request's critical path. For caller-visible time and recording losses, use
the [performance harness](../../scripts/performance/README.md).

## Common Incidents

| Symptom | Checks | Fix | Escalation |
|---|---|---|---|
| Scenario does not start | `make status`, `make logs` | `make restart`, then inspect lifecycle logs | Record recurring failures in `../internal/PROBLEMS.md`. |
| API unhealthy | `/health`, SQLite path, API logs | Run `make setup`, verify writable data dir | Check `INTEGRATIONS.md` for dependency expectations. |
| UI blank or stale | UI port, browser console, `ui/dist` freshness | `make setup` then `make restart` | Add troubleshooting entry if recurring. |
| CLI talks to old API | `search-hub status`, configured API base | Reinstall via `make setup` | Update CLI reference if command changed. |

## Backup / Restore

The generated template uses local SQLite state. Product scenarios must
define backup and restore procedures before production deployment.

| Data | Backup Procedure | Restore Procedure | Status |
|---|---|---|---|
| SQLite database | deferred | deferred | Define before deployment. |
| Blob files | deferred | deferred | Define if binary/blob domains remain. |

## Maintenance Tasks

| Task | Frequency | Command / Procedure |
|---|---|---|
| Validate tests | before handoff | `make test` |
| Inspect logs | as needed | `make logs` |
| Regenerate endpoints | after API endpoint changes | `make endpoints` |
| Regenerate UI strings | after i18n changes | `cd ui && pnpm strings:gen` |

## Escalation

Record known operational issues in
[`../internal/PROBLEMS.md`](../internal/PROBLEMS.md). Append meaningful
completed work to [`../internal/PROGRESS.md`](../internal/PROGRESS.md).

## Cross-References

- [`DEPLOYMENT.md`](DEPLOYMENT.md) — deployment tiers and release checklist
- [`OBSERVABILITY.md`](OBSERVABILITY.md) — logs, metrics, and health signals
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — common fixes
- [`../reference/configuration.md`](../reference/configuration.md) — runtime configuration
