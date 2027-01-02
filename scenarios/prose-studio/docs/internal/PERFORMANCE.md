# Performance — Prose Studio

## Timing library operations

Measure filtered library reads and typing latency independently of provider execution time. Keep the dataset, host conditions and measurement procedure with the result.

## Budgets

| Surface | Budget | Measurement | Status |
|---|---|---|---|
| UI build | 5-10 minutes accepted for current Vite module graph | lifecycle/test-genie build logs | inherited |
| API health | responsive under lifecycle health timeout | `/health` check | active |
| UI health | responsive under lifecycle health timeout | `/health` check | active |

## Current Measurements

| Measurement | Value | Source | Date |
|---|---|---|---|
| Filtered desk read, p95 of 25 requests per dataset | 18.52 ms on isolated backup, 30.34 ms on synthetic history | Desk projection rehearsal in a shared development workspace | 2026-12-29 |

## Known Constraints

- Vite production builds may process thousands of modules and take
  several minutes.
- Local timing depends on host load and dataset. Repeat the [desk rehearsal](../operations/DESK.md) before comparing changes.

## Regression Procedure

1. Run `make test`.
2. Capture relevant API/UI command timing.
3. For UI interaction regressions, use `ui/perf/README.md` and the
   provided capture template.
4. Record persistent findings in this document or
   [`PROBLEMS.md`](PROBLEMS.md) depending on whether they are accepted
   constraints or unresolved debt.

## Cross-References

- [`../operations/OBSERVABILITY.md`](../operations/OBSERVABILITY.md) — signals and telemetry
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — release checklist
- [`TESTING.md`](TESTING.md) — coverage and test expectations
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved performance debt
