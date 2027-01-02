# PP9 replay route evidence

The prospective full-week Planner-versus-manual comparison protocol and pending owner floor decision are recorded in the PP9 decision pre-registration (`~/.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/PP9-DECISION-PREREGISTRATION-20261210.md`). It is not a comparative result or PP9 decision closure.

Recorded: 2026-12-08 04:09 UTC  
Scenario source revision: `3d83e747656ef6e843d2cb2a702e688c1ae56bef` plus the dirty source files hashed below.

## Scope

This evidence covers the five `pp9-replay` targets and the `accepted schedule` and `refused scope` targets under `pp9-isolation`. The replay uses an isolated SQLite database and a fixed test clock. It does not change the Portfolio producer or the running Planner workspace.

## Run

```sh
PERSONAL_PLANNER_PORTFOLIO_LIVE_READER='["python3","~/.vrooli/portfolio/steward/bin/steward.py"]' \
  GOTOOLCHAIN=go1.26.11 GOCACHE=/tmp/pp-gocache GOTMPDIR=/tmp \
  go test ./handlers/portfolioread ./internal/portfolioread -count=1 -v
```

Result: exit 0. Both packages pass. The live read returned contract `portfolio.schedule-projection` version 1, complete/date-only semantics, five items, a fresh observation, and the same revision and item count on the repeat route read. The source revision digest was `sha256:0e87ba650a9a4e5f25e8779f11cd126d68fb6834f9e81723e90dec8e8d9f266c`; no item content was logged.

The isolated handler replay starts from an accepted item, then exercises source outage, partial data, stale data, an unsupported version, and an out-of-order observation. Each failure leaves the stored revision, schedule facts, and accepted decision intact. A compatible revision preserves acceptance with no schedule impact. A changed target date preserves the accepted snapshot and reports `review_required`. Contract tests verify explicit out-of-order rejection, typed identities, date-only semantics, freshness limits, and equivalence of omitted and empty dependency arrays.

## Target mapping

| Model target | Evidence |
|---|---|
| `healthy` | Real producer projection passes the Planner refresh route twice; contract and store tests pass. |
| `stale` | `TestRefreshFailuresAndChangesPreserveAcceptedBaseline/stale_projection` rejects it and reads back the accepted baseline. |
| `partial` | `TestRefreshFailuresAndChangesPreserveAcceptedBaseline/partial_projection` rejects it and reads back the accepted baseline. |
| `incompatible` | `TestRefreshFailuresAndChangesPreserveAcceptedBaseline/incompatible_version` rejects it and reads back the accepted baseline. |
| `out of order` | `TestRefreshFailuresAndChangesPreserveAcceptedBaseline/out_of_order` rejects it and reads back the accepted baseline; the domain test asserts `ErrOutOfOrder`. |
| `pp9-isolation` / `accepted schedule` | The same route matrix accepts an item, then verifies failed reads preserve its accepted state and a changed schedule retains its accepted item as the review baseline. |
| `pp9-isolation` / `refused scope` | `TestRefreshRouteRejectsUnverifiedCallersBeforeSourceRead` requires 401 and proves the reader invocation count stays zero. |
| `pp9-decision` / `unknown forecast and withdrawal` | `TestUnknownForecastAndWithdrawalPreserveAcceptedDecisionAndLockedWork` verifies an unknown forecast remains unknown, explicit withdrawal requests review while preserving the accepted date, and a locked personal allocation remains unchanged. |

## Tested source hashes

```text
79c0a922aac67da920f54b87b340ec9939d303a234d7d11b633e1ba0eb5e7b26  api/handlers/portfolioread/module_test.go
996e278873c1dde449b3f42a01db1867a4b44caef7c527404f6577c8a2b8c29a  api/internal/portfolioread/contract.go
791dadf836967021173950cc744921794a9637cb7f6e37b5b15e1e2d079c5395  api/internal/portfolioread/contract_test.go
```

## Limits

These results do not establish that Portfolio schedules and publishes while Planner and its transport are down, prove an independent second consumer, show a production-authorized route, or prove an authorized human's real weekly decision. The refusal test does not substitute for production identity authorization evidence. They do not cover revoked/withdrawn producer data, timezone-boundary scheduling, task-time or accuracy improvement, nor the PP8 and PP5 release gates.

## Authorized live read repeat — 2026-12-08

Reran the bounded owner route with the explicitly authorized read-only Portfolio CLI source. `TestLivePortfolioProjectionThroughRefreshRoute` passed through Planner's refresh handler: contract v1, a fresh complete projection with five items, stable revision on repeat read (`sha256:0e87ba650a9a4e5f25e8779f11cd126d68fb6834f9e81723e90dec8e8d9f266c`). No item titles or content were emitted. The same run passed the isolated source-outage, partial, stale, incompatible-version and out-of-order preservation cases, plus refusal before source access for an unverified caller. Both `handlers/portfolioread` and `internal/portfolioread` passed.

This establishes a fresh authorized producer read through Planner's real boundary and repeat stability. It still does not establish that a real person's scheduling decision improved: no owner-authorized Planner workspace decision was applied, and no item-level result was logged. Independent Portfolio operation, a second consumer, withdrawn-data cases and the remaining PP8/PP5 gates remain open.

## Current-source live route recheck — 2026-12-08 10:38 UTC

Reran the same authorized read-only CLI against the current shared source:

```sh
PERSONAL_PLANNER_PORTFOLIO_LIVE_READER='["python3","~/.vrooli/portfolio/steward/bin/steward.py"]' \
  GOCACHE=/tmp/pp-planner-go-cache GOTMPDIR=/tmp \
  go test ./handlers/portfolioread ./internal/portfolioread -count=1 -v
```

Exit 0. `TestLivePortfolioProjectionThroughRefreshRoute` passed with producer
`portfolio`, version 1, five items, `fresh=true`, and a stable repeated
revision (`sha256:0e87ba650a9a4e5f25e8779f11cd126d68fb6834f9e81723e90dec8e8d9f266c`).
The source-outage, partial, stale, incompatible-version and out-of-order cases
also passed, as did the typed-contract, accepted-baseline preservation, and
refusal-before-source-read checks. The CLI emitted only aggregate metadata; no
Portfolio item titles or content were printed.

This rechecks source behavior against the current Planner code. It does not
close the dated scheduling-improvement check: the five live O10 items still
have no target dates, and the route test does not record an owner's scheduling
decision or compare task time and explanation accuracy against manual lookup.

## Source absence and withdrawal wording — 2026-12-08

The Portfolio comparison now renders an explicit withdrawal as “withdrawn by
Portfolio” and an absent item as “omitted from the latest projection.” Empty
dates and statuses use “not supplied.” This preserves the contract's distinction
between an explicit source change and an item absent from the current snapshot.
`ui/src/features/portfolio/PortfolioPlanning.test.tsx` verifies both cases;
the focused Vitest run passed (9 tests). This is a clarity correction, not proof
of a dated live scheduling improvement.

## Uncertainty and target movement context — 2026-12-08

The comparison now always labels each item's uncertainty, including unchanged
`unknown` or `unverified` values, and renders the contract's optional target
history as first/current dates, move count, and reason. It omits the producer's
`who` field from the planning view. Omitted and withdrawn items keep distinct
uncertainty labels, and the screen explains that these are calendar dates with
no implied timezone conversion. The API type and component fixture cover
these fields; the focused Portfolio component suite passed (10 tests), and UI
type-check plus generated-string consistency passed. The live O10 projection
still supplies no target dates, so this improves interpretation of projections
that do carry history without closing the live dated-decision finish line.

An aggregate-only read of the current producer output reconfirmed five items,
zero target dates, zero forecast ranges, zero target histories, and `unknown`
uncertainty for all five (version 1; revision unchanged). No item content was
printed. This confirms the UI now has an honest uncertainty label for this
source, while a real date-based scheduling comparison still needs a dated
authorized projection.

## Synthetic slipped-dependency schedule replay — 2026-12-08

`TestPortfolioSlipCanDriveAReversibleCalendarMove` composes the real Planner
Portfolio refresh/acceptance handler with the real calendar move-proposal
routes and SQLite repositories in disposable test storage. A synthetic dated
milestone depends on a foundation item; its accepted target moves from
2026-12-10 to 2026-12-12. Planner retains the old accepted baseline and reports
`review_required`. A scheduled personal commitment on the slipped-to date is
previewed for 2026-12-13 alongside a second competing personal commitment.
Preview leaves both untouched; apply moves only the selected item and leaves
the competing commitment in place; undo restores the original two-item day.
The accepted Portfolio baseline is read back intact after undo.

```sh
GOTOOLCHAIN=go1.26.11 GOCACHE=/tmp/pp-planner-go-cache GOTMPDIR=/tmp \
  go test ./handlers/portfolioread ./internal/portfolioread -count=1
```

Both packages passed. This proves a repeatable synthetic end-to-end disruption
path, preserves competing personal work, and protects the accepted decision
across apply/undo/reopen. The live O10
projection remains undated, and this synthetic test has no human timing or
accuracy comparison; the authorized weekly improvement finish line remains
open.

## Unknown forecast and explicit withdrawal replay — 2026-12-08

Added `TestUnknownForecastAndWithdrawalPreserveAcceptedDecisionAndLockedWork`.
The replay starts with a fresh, dated source item whose forecast uncertainty is
explicitly `unknown` and has no forecast range. After the user accepts the
source date, the next complete source revision withdraws that item. Planner
reports a `withdrawn` change with `review_required`, retains the accepted
2026-12-10 baseline, and leaves a locked personal calendar allocation on that
date unchanged.

```sh
GOCACHE=/tmp/pp-planner-go-cache GOTMPDIR=/tmp \
  go test ./handlers/portfolioread -run '^TestUnknownForecastAndWithdrawalPreserveAcceptedDecisionAndLockedWork$' -count=1 -v
GOCACHE=/tmp/pp-planner-go-cache GOTMPDIR=/tmp \
  go test ./handlers/portfolioread -count=1
```

Both commands passed. This closes the synthetic unknown-forecast/withdrawal
case. It does not demonstrate a human decision on dated live Portfolio facts
or the owner's real weekly scheduling improvement.

The Portfolio panel now uses the Planner translation registry for its user
copy in English, Arabic, and Japanese, including interpolated change summaries
and recovery actions. Inputs have explicit label associations, and its tests
query the same registered keys. The locale parity and Portfolio component
checks passed together (15 tests); targeted ESLint and UI type-check passed.

## UI move undo cache recovery — 2026-12-08

The Portfolio impact-day review now invalidates its own day-schedule query after a successful undo, alongside Today and calendar views. Previously the allocation could be restored on the server while the still-open review panel retained its cached pre-undo day. The component journey now asserts three reads: initial impacted day, post-apply refresh, and post-undo refresh.

```sh
pnpm exec vitest run src/features/portfolio/PortfolioPlanning.test.tsx
```

Result: 10 tests pass. This closes a UI cache-recovery defect in the synthetic apply/undo path; it does not replace the open authorized dated-decision or human time/accuracy finish line.

## Portfolio decision-panel accessibility — 2026-12-08

Added an axe scan in the populated, expanded move-review state: a changed
Portfolio commitment with a dependency, provenance and uncertainty context,
plus a scheduled-work selector. `pnpm exec vitest run
src/features/portfolio/PortfolioPlanning.test.tsx` passes all 11 tests,
including the axe scan with no violations. This covers the new Planner-owned
decision panel only; it does not close PP2's six-screen accessibility matrix
or PP8's independent usability gate.

## Civil-date slip across DST — 2026-12-08

Added a reconciliation regression for a Portfolio target/forecast spanning
the 2027-03-14 spring DST boundary. After the target slips one civil day,
Planner preserves the exact before/after dates and the previously accepted
baseline, while marking the change for review. The test passes in both
`America/Los_Angeles` and `Pacific/Kiritimati`, demonstrating that host timezone
does not shift the date-only contract values.

```sh
TZ=America/Los_Angeles GOTOOLCHAIN=go1.26.11 GOCACHE=/tmp/pp-portfolio-go-cache GOTMPDIR=/tmp \
  go test ./internal/portfolioread -run '^TestReconcilePreservesCivilDatesAcrossDSTBoundary$' -count=1
TZ=Pacific/Kiritimati GOTOOLCHAIN=go1.26.11 GOCACHE=/tmp/pp-portfolio-go-cache GOTMPDIR=/tmp \
  go test ./internal/portfolioread -run '^TestReconcilePreservesCivilDatesAcrossDSTBoundary$' -count=1
```

Both timezone-specific runs pass, as does the full
`go test ./internal/portfolioread -count=1` package run. This validates the
consumer contract and accepted-date preservation; it does not replace the
authorized live scheduling decision.

## Replay contract qualification — 2026-12-10

Audited the current synthetic replay against `pp9-replay` and `pp9-isolation`.
Existing cases cover healthy typed/date-only projections, DST-safe civil dates,
compatible version-1 additive fields, unavailable/partial/stale/incompatible
reads, out-of-order observations, accepted schedule preservation, restart via
a fresh store over the same SQLite workspace, and unresolved-review recovery
after repeat reads and reopen. The existing isolation route test refuses an
unverified caller before invoking the source reader. Coverage is synthetic;
no live Portfolio read, credential/grant check, calendar disposition, or
provider/deployment action was performed for this qualification.

One malformed-input gap was closed: duplicate JSON object keys previously
inherited Go's last-value-wins decoding behavior. `Decode` now rejects duplicate
keys at any nesting level while continuing to allow additive unknown fields,
which is the tested compatible-evolution behavior. New regressions reject a
duplicate envelope version and duplicate item status; the existing additive
field fixture remains in the same package test.

```sh
cd scenarios/personal-planner/api
GOCACHE=/tmp/pp9-replay-gocache GOTMPDIR=/tmp \
  go test ./internal/portfolioread ./handlers/portfolioread -count=1
```

Result: exit 0; `internal/portfolioread` and `handlers/portfolioread` pass.
This command does not set the opt-in live-reader environment variable, so the
live producer route is not exercised. The qualified synthetic replay does not
prove Portfolio continues scheduling/publishing with Planner or transport
down, production-authorized identity, a real human weekly scheduling decision
or its time/accuracy improvement, independent producer operation, or PP8/PP5
acceptance. Those proofs remain owner/operator and live-infrastructure work.

The personal-planner scenario has no `STATUS.md` file to update or cross-link.
This receipt is cross-linked from `docs/internal/PROGRESS.md`; it should be
linked from the PP9 status home if one is established.

## Dependency state clarity — 2026-12-08

Dependency labels now include the latest source status and distinguish four
cases: a current blocked commitment, a withdrawn item, an item omitted from
the latest projection, and an unknown reference. Status labels and the
interpolated dependency summary are localized in English, Arabic, and Japanese.
The regression uses synthetic Portfolio data and asserts each rendered label.

```sh
cd scenarios/personal-planner/ui
pnpm strings:gen
pnpm exec vitest run src/features/portfolio/PortfolioPlanning.test.tsx
pnpm type-check
```

Result: Portfolio UI 12/12 tests pass; generated string consistency and
TypeScript checks pass. This improves dependency interpretation for a saved
projection. It does not prove a real upstream slip changed the owner's
schedule or close PP9's authorized decision finish line.

## Dated Portfolio projection through Planner boundary — 2026-12-08

The opt-in live refresh-route proof accepts a validated line identifier and
requires at least one future dated commitment. Its default is O15, whose
authorized, read-only projection currently contains eight items, four with
target dates. Planner's actual Portfolio refresh handler read the producer
projection twice into disposable SQLite and preserved a stable revision. The
same test then accepted one dated Portfolio baseline and created a synthetic
calendar conflict on that source date. Preview left the allocation untouched;
apply moved it to the next date, and undo restored it. Readback confirmed the
accepted Portfolio baseline remained intact. The run logged only line ID,
revision, counts, and aggregate outcomes; it did not emit item titles or read
or mutate Planner's personal calendar.

```sh
PERSONAL_PLANNER_PORTFOLIO_LIVE_READER='["python3","~/.vrooli/portfolio/steward/bin/steward.py"]' \
  PERSONAL_PLANNER_PORTFOLIO_LIVE_LINE=O15 \
  GOCACHE=/tmp/pp-planner-go-cache GOTMPDIR=/tmp \
  go test ./handlers/portfolioread ./internal/portfolioread -count=1
```

Result: both packages pass with eight items, four dated items, a fresh read,
stable repeat revision (`sha256:d5d10497fd87330a8c22ef03baa5b64840573f640409da737f083c9a12aab3ec`),
and a feasible reversible move over the live source date. This closes the live
source-to-compare/preview/apply/undo integration proof in isolated data. It
does not prove a human made a better scheduling decision or measure decision
time/accuracy; the personal calendar was intentionally not read or changed.

## Open decision panel follows a slipped source date — 2026-12-08

Reviewing the real route surfaced a UI recovery defect: after a Portfolio
refresh changed a commitment's target date, an already-open move review kept
querying the previously affected day and retained that date as its proposed
move target. A preview made against the old source date could also remain
visible. The panel now follows the new source date while its fields still hold
their source-derived defaults, preserves dates the person explicitly chose,
and clears the stale availability preview and error so a fresh check is
required.

The focused UI regression simulates a slipped source item after the owner opens
the review and previews a move. It verifies both default dates follow the new
source date, the day-schedule query reloads for that date, and the old preview
disappears. A second regression verifies manually selected schedule and target
dates survive the refresh.

```sh
pnpm exec vitest run src/features/portfolio/PortfolioPlanning.test.tsx
pnpm type-check
pnpm exec eslint src/features/portfolio/PortfolioPlanning.tsx src/features/portfolio/PortfolioPlanning.test.tsx
```

Result: 14 focused tests pass, generated strings and TypeScript pass, and both
changed files pass targeted ESLint. This closes the open-panel target-slip
recovery defect. The authorized producer read and reversible move are covered
by the live-route evidence above; this UI regression uses mocked transport and
does not measure a human's scheduling accuracy or task time.

## Source event instants and owner dates survive partial and unavailable reads — 2026-12-10

`TestScheduleConsumerRetainsCompleteSnapshotAcrossPartialAndUnavailableReads`
now covers two timed source events on the 2027 New York DST transition day:
`2027-03-14T01:30:00-05:00` and `2027-03-14T03:30:00-04:00`. It also carries a
separate date-only owner work value (`2027-03-14`, `wanted-by`,
`America/New_York`). The test checks those source-provided values remain intact
after initial storage, a newer partial observation, and a source-unavailable
observation. The partial and unavailable states keep the complete revision as
last-good.

```sh
cd scenarios/personal-planner/api
GOTOOLCHAIN=go1.26.11 GOCACHE=/tmp/pp9-g10-time-edge-gocache GOTMPDIR=/tmp \
  go test ./internal/portfolioread -run '^TestScheduleConsumerRetainsCompleteSnapshotAcrossPartialAndUnavailableReads$' -count=1
```

Result: pass (`ok personal-planner/internal/portfolioread 0.023s`). This is a
synthetic persistence and uncertainty-state check. It proves the consumer does
not normalize source time strings while retaining last-good data; it does not
decide whether either timed fact is an appointment, establish owner date
semantics, exercise a live route/process outage, or close G10/PP9.

## Schedule route refuses a mismatched workspace pin — 2026-12-10

Added `TestLiveScheduleRejectsMismatchedWorkspaceBeforeSourceRead`. A verified
human principal pinned to one private workspace supplies a different
`X-Personal-Planner-Workspace` value. The route returns 401 with private/no-store
cache policy before invoking the Portfolio schedule reader; the test asserts
zero source reads. This adds route-level refusal evidence for the Planner
workspace boundary without loading another workspace's data.

```sh
cd scenarios/personal-planner/api
GOTOOLCHAIN=go1.26.11 GOCACHE=/tmp/pp9-g10-isolation-gocache GOTMPDIR=/tmp \
  go test ./handlers/portfolioread -run '^TestLiveScheduleRejectsMismatchedWorkspaceBeforeSourceRead$' -count=1
```

Result: pass (`ok personal-planner/handlers/portfolioread 0.184s`). This is a
synthetic request-boundary check. It does not establish runtime identity
configuration, cross-database tenant routing, Portfolio source authorization,
or `pp9-isolation` completion.

## PP9 apply/undo and reopened-review preservation — 2026-12-10 11:24 UTC

Operator stance: “...the most reliable setup is one where the agents are antifagile to our infra, meaning all of the planning should still work just fine even if personal-planner or other scenarios are broken or experience downtime. But at the same time, I do want to make sure that all things we have planned to progress these projects are properly stored in a data-driven, ssot way and that the portfolio steward can see everything and that personal-planner can see it too.”

Re-ran two focused synthetic cases on the current tree for the `pp9-decision`
target `apply undo reopen review`:

```sh
cd scenarios/personal-planner/api
GOCACHE=/tmp/pp9-decision-gocache GOTMPDIR=/tmp \
  go test ./handlers/portfolioread -run '^TestPortfolioSlipCanDriveAReversibleCalendarMove$' -count=1
GOCACHE=/tmp/pp9-decision-gocache GOTMPDIR=/tmp \
  go test ./internal/portfolioread -run '^TestStorePersistsSnapshotAndPreservesAcceptedWorkAcrossRefreshes$' -count=1
```

Both passed (`handlers/portfolioread` 0.224s; `internal/portfolioread`
0.765s). The first composes the refresh/acceptance handler and calendar
move-proposal routes over a disposable SQLite database: the synthetic source
slip creates `review_required`, preview leaves two commitments intact, apply
moves only the selected item, undo restores both placements, and the accepted
Portfolio baseline remains unchanged. The second closes and reopens a temporary
file-backed SQLite workspace with an accepted item and unresolved changed-date
review, confirms the review persists, then verifies an explicit acceptance
resolves it while stale, partial, and out-of-order inputs remain rejected.

The tested source files are pinned by SHA-256: `api/handlers/portfolioread/module_test.go`
`a0aeb3a64773a2a077cb4bdb69377fc787c2eab786b167aa69dcd05fbd1c61b0` and
`api/internal/portfolioread/store_test.go`
`b7bbb58784981b3d6f3a09ce34a50aa6ca395201bd62742f1405cd7ec9f1206e`.
This supports only the synthetic apply/undo/reopen-review model target. It does
not prove Focus/Review usability for a real week, approved floors, an authorized
source route, human accuracy or time improvement, or the complete `pp9-decision`
check. No live calendar or owner source data was read or changed.
