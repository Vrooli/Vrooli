# Performance — Personal Planner

## Purpose Of This Document

Budgets, current measurements, constraints and the regression procedure. The
measurements below are API and data-path timings; the retired UI's route and
scene measurements were removed with it. The v4 Observatory UI has not yet
been measured at reference scale.

## Budgets

Product targets from the implementation plan §23.6. These are release
goals, not measured results.

| Surface / operation | Target | Notes |
|---|---|---|
| Today / day API read | p95 < 500 ms | The Today view answers "what can I usefully do now?"; the scene must not gate this. |
| Native command acknowledgment | p95 < 500 ms | A mutation through the one authoritative command surface acknowledges quickly (canonical success may follow for async work). |
| First useful Today (perceived) | < 2 s | First real content is visible within 2 s; **decorative scene artwork must not block it**. |
| Interactive proposal generation | < 2 s for ≤ 200 items over ≤ 28 days | Larger scopes run asynchronously with visible progress rather than blocking interaction. |
| Forecast refresh | visible result < 5 s | While recomputing, the prior forecast is labeled "updating," never shown as current. |
| Reference-scale datasets | 1,000 work items / 10,000 events / 10,000 actuals | The bounded dataset sizes the above budgets are expected to hold at. |

Inherited platform/lifecycle budgets (from the generated template, not
product targets):

| Surface | Budget | Measurement | Status |
|---|---|---|---|
| UI build | 5–10 minutes accepted for current Vite module graph | lifecycle/test-genie build logs | inherited |
| API health | responsive under lifecycle health timeout | `/health` check | active |
| UI health | responsive under lifecycle health timeout | `/health` check | active |

## Current Measurements

December 2 reference-scale replays (Workflow Health runs
`e4f3feb5-e591-4e4e-96e5-4f37a2096c6c`, `eeb2d3ee-09dc-45c1-9a65-2c10930d4045`,
`ffc9e493-e92d-44ff-aa44-33ee56de6bc2`), fixture of 1,000 work items, 10,000
events, 10,000 allocations and 10,000 actuals, in a routed test pool with
zero primary writes:

| Operation | Result |
|---|---|
| Today allocations read (50 warm) | 11.0–15.2 ms median, 12.2–21.0 ms p95 |
| Native task create acknowledgment (50 warm) | 2.4–3.35 ms median, 3.1–6.8 ms p95 |
| Forecast refresh after a capture | 228–335 ms visible |
| Interactive proposal, 200 candidates over 28 days (30 warm) | 290 ms p95 |
| Background proposal, 1,000 candidates over 90 days | 1.50 ms acknowledge, 778 ms median to ready |
| Native backup of 21,004 records (26.8 MB) | 514 ms export; about 1 s each to validate and restore |
| Review completion window query (10,000 history rows) | 0.36 ms p95 with the window, 44 ms without |

### UI bundle (2026-12-19, production build)

Sizes as Vite reports them (kB, minified).

| JavaScript | Before | After |
|---|---:|---:|
| Main chunk | 1,137.8 kB (351.6 kB gzip) | 847.5 kB (261.8 kB gzip) |
| Everything fetched to show Today (main + Today chunks) | 1,152.9 kB (357.0 kB gzip) | 865.2 kB (268.7 kB gzip) |
| Arabic / Japanese catalogs | in the main chunk | 64.1 / 60.0 kB, fetched only in that language |
| iframe bridge child | in the main chunk | 35.0 kB, fetched only when embedded |
| Drawers, popovers, capture palette | in the main chunk | 0.2–15.9 kB each, preloaded when idle |
| Sharing, your data, calendar connections, service health | in the main chunk | with the Settings and Calendar chunks |

The rest of the main chunk is framework and runtime: `@bufbuild/protobuf`,
`react-router`, `react-dom`, i18next, React Query, Connect, the string
registry and the English catalog, plus about 70 KB unminified of
`tailwind-merge` that the library's `ErrorBoundary/1` pulls in through
`ErrorState` (a recorded gap in
[`../reference/component-library-gaps.md`](../reference/component-library-gaps.md)).
The main chunk is still above Vite's 500 KB warning.

Physical launcher (installed Hisense Portal, retired UI): warm opens returned
both Today reads in 2.1–2.4 s against a 2.5 s target. Re-measure with the v4 UI.

## Known Constraints

These are architectural constraints implementation must respect so the
budgets above are achievable and stay achievable.

- **Do not run the long-horizon scheduling/forecast solver on every
  keystroke, timeline tick, hover, or theme change.** Expensive
  recomputation must be **debounced and coalesced**, and superseded runs
  cancelled by revision — a newer input invalidates an in-flight
  computation rather than racing it. The solver is a pure kernel over an
  immutable snapshot; it is invoked deliberately, not reactively on every
  UI event.
- **Scenery must never block first content.** Scene plates are local
  WebP files behind the page, the star field is drawn on a canvas, and
  Scenery Off removes both. The first useful Today renders without them.
- **The first load carries only the frame and Today.** Pages, every
  drawer, popover and the capture palette, the non-English catalogs, the
  embedded-only iframe bridge child and the Nutrition handoff redirect are
  separate chunks. Overlays preload when the browser is idle. Keep new
  overlays in `overlays/layers.tsx`'s lazy registry, name another area's
  cache entries through `data/queryKeys.ts`, not its hooks module, and keep
  Settings-only data in its own module (`data/sharing.ts`,
  `data/portability.ts`, `data/integrations.ts`, `data/health.ts`) rather
  than in `data/settings.ts`, which Today loads.
- **Bound the expensive shapes:** recurrence expansion is bounded (never
  materialize an unbounded series), history is paginated, and dense
  lists/timelines are virtualized so large workspaces stay interactive at
  reference scale.
- **Async over blocking for large work:** proposals beyond the interactive
  threshold (> 200 items or > 28 days) run as coalescing background jobs
  with visible progress; forecast refresh coalesces; the UI shows honest
  pending/updating/stale states rather than freezing.
- Vite production builds may process thousands of modules and take several
  minutes (inherited template constraint).

## Regression Procedure

1. Run `make test`.
2. Time the affected operation (Today read, command acknowledgment,
   proposal, forecast, transfer) against the reference-scale dataset in a
   routed Workflow Health lease.
3. For UI interaction, build a profile bundle (`pnpm run build:profile`;
   `ui/src/lib/profiler.ts` emits user timing) and capture a trace.
4. Compare with the budgets; a regression past a budget is a defect.
5. Record accepted constraints and measurements here, unresolved debt in
   [`PROBLEMS.md`](PROBLEMS.md).

## Cross-References

- [`../operations/OBSERVABILITY.md`](../operations/OBSERVABILITY.md) — signals and telemetry
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — release checklist
- [`../concepts/FLOWS.md`](../concepts/FLOWS.md) — coalescing jobs, forecast refresh, proposal apply
- [`TESTING.md`](TESTING.md) — coverage and test expectations
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved performance debt
