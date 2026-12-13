# PP2 six-screen route accessibility baseline — 2026-12-08

The real route table was mounted through `TestAppRouter` in English with the
full AppShell and its current lazy route chunks. Each route was allowed to
resolve, then React async updates were settled under `act` before axe ran.

```sh
pnpm exec vitest run src/layout/AppShell.a11y.test.tsx
```

Result: 8 tests pass. Axe reports no violations on Today, Plan, Goals, Focus,
Review, or Settings in their default test data; the other two checks cover the
shell's primary navigation, main region, and skip link. The wait for the lazy
page and its async updates is necessary: waiting only for query activity to
stop produced React act warnings and did not reliably scan the intended page.

This is a route-level automated baseline, not PP2 or PP8 acceptance. It does
not by itself cover all dense/disrupted states, every Plan mode, Day/Night/Auto,
phone and desktop viewports, keyboard-only behavior, 200% zoom, reduced motion,
manual WCAG review, or independent task trials. Those target cells remain
open.

## Plan Capacity with occupied and provider time — 2026-12-08

Extended the existing F01 Capacity journey with an axe scan over the Plan page
in a populated state: accepted work, provider busy time and freshness, whole-day
capacity, remaining-day budget, and two capacity breakdowns. The whole PlanPage
test module passed (52 tests), including this populated-page axe scan:

```sh
pnpm exec vitest run src/pages/PlanPage.test.tsx
```

This adds one real data-rich planning state to the baseline. It does not
establish accessible rendering of a crowded multi-day schedule or the other
viewports and input modes above.

## Plan crowded week — 2026-12-08

Expanded the existing accepted-allocation week projection fixture to five
items across three weekdays, with distinct work labels and durations. The Plan
week was scanned after its content assertions; both the focused case and the
whole PlanPage module passed:

```sh
pnpm exec vitest run src/pages/PlanPage.test.tsx -t 'projects accepted allocations as a week'
pnpm exec vitest run src/pages/PlanPage.test.tsx
```

The full module passed 52 tests. This is a synthetic crowded-week jsdom case;
it does not cover responsive layout, real browser interaction, or disrupted
and stale-source states.

## Placement acceptance source recheck — 2026-12-08

Rechecked the earlier PP-UX-02 `Placing…` hang against current source. The
transaction-bound routine recheck remains covered by
`TestSQLiteApplyProposalRechecksRoutinesWithSingleConnection`, and the Plan UI
still covers preview followed by explicit acceptance, stale proposals,
uncertain retries, mobile recovery and reverse-preview behavior.

```sh
GOCACHE=/tmp/pp-go-goals-cache GOTMPDIR=/tmp \
  go test ./internal/calendar \
  -run '^TestSQLiteApplyProposalRechecksRoutinesWithSingleConnection$' -count=1
pnpm exec vitest run src/pages/PlanPage.test.tsx -t 'placement'
```

Result: the API regression passed; the focused PlanPage selection passed **5
cases** (47 skipped). This is source-test evidence. It does not prove a current
browser-to-API journey or independent persisted allocation readback. P09 and
P22 therefore remain partial and open; the old hanging-apply description is
superseded by the resolved regression, while the live acceptance requirement
is not.
