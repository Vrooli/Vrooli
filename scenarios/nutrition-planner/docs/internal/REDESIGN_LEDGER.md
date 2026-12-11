# Redesign ledger — Nooch

## Historical ledger — superseded

This record preserves earlier findings, status and evidence. The [progress log](PROGRESS.md) records current implementation and validation evidence.

The usage rules and observations below describe the historical convergence process. They do not authorize new writes, dispatch or acceptance through this file.

- **Plan and definition of done:** [`REDESIGN_PLAN.md`](REDESIGN_PLAN.md)
- **Operator feedback:** [`OPERATOR_FEEDBACK.md`](OPERATOR_FEEDBACK.md)
- **Visual target:** [`../reference/mockups/README.md`](../reference/mockups/README.md)

## How to use this file

Historical procedure retained for provenance; use the current destinations above for active delivery.

1. **Status board** — update milestone and surface rows as work lands. A row
   moves only with evidence in the evidence index.
2. **Findings** — every defect, gap, or quality problem gets an `F-nnn` id, the
   pass or slice that found it, and a status. Resolve with a receipt (what
   changed, and the command output, test, or capture that proves it). Never
   delete a finding; mark it `resolved` or `wont-fix` with the operator's recorded
   decision.
3. **Pass log** — each fresh hostile review pass gets an entry with what it
   judged and its material findings. Done requires **two consecutive entries with
   zero material findings** and no open operator feedback.
4. **Checkpoint** at the end of every slice: changed / verified / remaining /
   unverified.

## Retired delivery records

Commit `09de6fb06eba2be958bc7c8ff42d52812233fa29` retired the scenario’s finite delivery goal home. Its predecessor retains the goal, acceptance obligations, queue, feedback, installs, target qualifications, workaround log, epochs, and committed evidence. Read the historical goal from a repository root with:

```bash
git show 1f4f1d0485375c88ad10c0625ab823d778bd2105:scenarios/nutrition-planner/docs/internal/goal/GOAL.md
```

Use the same revision for the sibling records. The [selected product specification](../reference/product-specification.md) and [visual acceptance contract](../reference/selected-2026-10-03/VISUAL-ACCEPTANCE.md) record the approved scope and acceptance criteria.

## Status board

### Milestones ([`REDESIGN_PLAN.md`](REDESIGN_PLAN.md) §5)

| Milestone | Status | Exit proof |
| --- | --- | --- |
| D0 Foundation repair and inventory | not started | — |
| D1 Visual foundation + Today fidelity proof | not started | — |
| D2 Collection and recipe | not started | — |
| D3 Today and Week | not started | — |
| D4 Groceries, Kitchen, onboarding | not started | — |
| D5 Explore and cooking depth | not started | — |
| D6 Production artwork | not started | — |
| D7 Adapters | not started | — |
| D8 Migration, portability, release review | not started | — |

### Surface fidelity (captures versus mockups)

Verdicts: `not built` · `built, not compared` · `gaps open` (list F-ids) ·
`matches` (both appearances, phone and desktop, nonideal states). The desktop and
phone columns are the two compositions; record intermediate-width (768, 1024,
320 px, 200 % zoom) verdicts in the finding or checkpoint that covers them, and
judge pairs without a mockup by the derivation rule in the mockups guide.

| Surface | Mockups | Light desktop | Light phone | Evening desktop | Evening phone | Nonideal states |
| --- | --- | --- | --- | --- | --- | --- |
| Shell and navigation | all | not built | not built | not built | not built | — |
| Today (scene) | `today-sunroom-light.png`, `today-evening-kitchen-dark.png` | not built | not built | not built | not built | — |
| Today (editorial, minimal) | `today-editorial-light.png` | not built | not built | not built | not built | not built |
| Week | `week-light.png`, `week-evening.png` | not built | not built | not built | not built | not built |
| Meals | `meals-light.png`, `meals-evening.png` | not built | not built | not built | not built | not built |
| Explore | `explore-light.png` | not built | not built | not built | not built | not built |
| Recipe detail (Reading) | `recipe-detail-light.png` | not built | not built | not built | not built | not built |
| Recipe map | (no mockup; At a glance entry in `recipe-detail-light.png`) | not built | not built | not built | not built | not built |
| Cooking | `cooking-evening.png` | not built | not built | not built | not built | not built |
| Groceries (Review, Shop) | `groceries-light.png`, `groceries-evening.png` | not built | not built | not built | not built | not built |
| Kitchen On hand | `kitchen-on-hand-light.png`, `kitchen-on-hand-evening.png` | not built | not built | not built | not built | not built |
| Kitchen Equipment | `kitchen-equipment-light.png` | not built | not built | not built | not built | not built |
| Kitchen Preferences | (no mockup) | not built | not built | not built | not built | not built |
| Onboarding | (no mockup) | not built | not built | not built | not built | not built |
| Settings | (no mockup) | not built | not built | not built | not built | not built |
| Long editor (recipe editor) | (no mockup) | not built | not built | not built | not built | not built |

### Convergence

| Consecutive empty hostile passes | Open findings | Open operator feedback | Image generation spend (cap US$15, D-043) |
| --- | --- | --- | --- |
| 0 | 16 | 1 (OF-003) | $0.00 |

## Findings

Seeded from the 2026-09-22 audit; each blocker's detail and fix direction is in
[`REDESIGN_PLAN.md`](REDESIGN_PLAN.md) §3.2.

| ID | Found by | Finding | Status | Resolution and evidence |
| --- | --- | --- | --- | --- |
| F-001 | audit 2026-09-22 | B1 — no principal in the local runtime; every workspace RPC returns 401 | open | |
| F-002 | audit 2026-09-22 | B2 — `profile.Get` returns raw no-rows; fresh workspaces hit Internal errors | open | |
| F-003 | audit 2026-09-22 | B3 — swap and feedback unmarshal an empty plan before any save | open | |
| F-004 | audit 2026-09-22 | B4 — one whole-plan JSON row per workspace; Today and Week overwrite each other | open | |
| F-005 | audit 2026-09-22 | B5 — no plan read model; pages regenerate a draft on every mount | open | |
| F-006 | audit 2026-09-22 | B6 — Settings data health calls the SPA path instead of `/api/v1/diagnostics` | open | |
| F-007 | audit 2026-09-22 | B7 — planning ignores the profile's excluded groups | open | |
| F-008 | audit 2026-09-22 | B8 — recipes cannot be edited, so evidence and groups are always missing | open | |
| F-009 | audit 2026-09-22 | B9 — profile scan collapses identical JSON lists | open | |
| F-010 | audit 2026-09-22 | B10 — UTC date computation shifts local days | open | |
| F-011 | audit 2026-09-22 | B11 — random idempotency key per `ensureWorkspace()` call | open | |
| F-012 | audit 2026-09-22 | B12 — non-transactional recipe writes | open | |
| F-013 | audit 2026-09-22 | B13 — no versioned migrations | open | |
| F-014 | audit 2026-09-22 | B14 — PDF export depends on a host font | open | |
| F-016 | docs session 2026-09-22 | Test Genie `docs` phase still fails on residual debt: 3 `content_issue` (manifest self-flagging its own forbidden-placeholder token and requiring headings for the removed `notes` example — both fixed in the manifest 2026-09-22; the generated `api-endpoints.md`/`cli-commands.md` still show a `<domain>` placeholder), 1 `placeholder_style` in generated `cli-commands.md` (quoted by hand 2026-09-22; regeneration may reintroduce it), 1 `broken_external_link` (every nih.gov URL answers 403 to this host, so the valid NIH ODS link in Appendix A §6.6 cannot be verified here), ~280 `unmarked_number` style warnings | open | Regenerate the reference docs from the real API/CLI during D0 and keep their placeholders quoted; decide the NIH link and the unmarked-number lint with evidence. Runs `20260922-210930-c1264609`, `20260922-211925-5ed75a24`. |
| F-015 | docs session 2026-09-22 | Requirements auto-sync promoted 93 ref-less requirements to `complete` from a phase-level pass (test-genie defect); sync disabled per module (D-037) | open | Reverted to `planned` 2026-09-22. Close when every module whose validations carry real `[REQ:<ID>]` refs has `auto_sync_enabled: true` again and a run shows only referenced requirements promoted. |

## Pass log

Copy this template for each fresh hostile review pass.

```markdown
### Pass N — YYYY-MM-DD

- Judged: fidelity (surfaces/appearances/viewports captured), behaviour (journeys and cases run), honesty, code maturity, accessibility, performance, docs.
- Commands and captures: <commands with run ids; capture locations>
- Material findings: F-nnn, F-nnn … (or "none")
- Consecutive empty passes after this pass: N
```

_No passes yet._

## Checkpoints

Append one entry per completed slice.

```markdown
### YYYY-MM-DD — <slice>

- Changed: …
- Verified: <command → result>
- Remaining: …
- Unverified: …
```

### 2026-12-01 — experience, security and owner-validator follow-up

- Changed: added the Recipe Map allocation view and local brand assets; tightened UI JSON boundaries and API-base ownership; repaired the CLI list primitive; documented exact V1 proto compatibility debt; improved the owned security, storage, proto, program and ui-health validators.
- Verified: API and CLI suites, UI type-check/lint/build and 746 UI tests; Test Genie unit `20261201-115748-437f8237`; storage scenario and isolation validation; proto validation; quality-health; SDA dependency health; fresh comprehensive Test Genie `20261201-122050-8a72b944`.
- Remaining: comprehensive status is 23/30 passed, four failed, one skipped and two not evaluated. BAS account is missing for seven workflows; the preserved pinned snapshot has 30 Gitleaks findings; channel-conformance and launch-video media providers are unavailable. The exact selected visual matrix, reviewed production artwork, configured optional providers, and personal timed baseline remain open.
- Unverified: comprehensive BAS runtime journey, credential-leak proof, two consecutive empty hostile passes, and public serving of the candidate. No Nooch restart/deployment or database change occurred.

### 2026-12-02 — Week agenda and plan management

- Decision `week-agenda-first-20261202`, approved by the operator after reviewing the interactive comparison. The phone opens on the selected day, the desktop presents dates as cards in a week overview, and plan management sits under Plan tools. First-plan and unsaved-draft actions remain visible when applicable.
- The desktop overview preserves dragging into reviewed move, with the Move action available to keyboard and touch users. Nutrition, prep, export, weekly drafts, checkout budget, meal disclosures and URL scope use the existing scenario operations.
- Verified with scoped Week tests, scenario unit validation, and the saved demo at 320, 393 and 1280 CSS pixels in light and dark. The comparison and receipts live in the Experience Engineering experiment `nooch-week-review-20261202`. Native phone chrome is outside this verification.
- The week strip remains scenario-owned until a second interactive consumer establishes a common contract. RCL planner fixtures teach the saved, empty, unsaved, and translated-label tab compositions.

## Evidence index

Commands, run ids, capture sets, and asset-manifest validations referenced by the
status board and findings.

| Date | Evidence | Result |
| --- | --- | --- |
| 2026-09-22 | `business-health validate scenario nutrition-planner` after the documentation update | `No business-contract findings`. |
| 2026-09-22 | `vrooli scenario requirements validate nutrition-planner --json` | `PASSED`; 161 requirements, all `planned`; traceability L0 (no evidence yet). |
| 2026-09-22 | `experience-manager spec validate nutrition-planner --json` | `PASSED`, 0 findings; 10 draft pages, 3 deprecated tombstones, 9 draft journeys. |
| 2026-09-22 | Test Genie run `20260922-205742-7edb0e18` (comprehensive, 27 phases; launcher not identified) | Failed on pre-existing code debt (portability, contracts, ui-health, dependencies, docs, workflow, security, skill-set). Its requirements sync produced the false promotions in F-015. |
| 2026-09-22 | Test Genie run `20260922-210637-adf9f222` (`docs,business,experience`) | business passed, experience passed, docs failed on 11 broken template command snippets, since fixed. |
| 2026-09-22 | Test Genie run `20260922-210930-c1264609` (`docs`) | Reference integrity L3; residual findings recorded as F-016. |
| 2026-09-22 | Test Genie run `20260922-211925-5ed75a24` (`docs`) after the cold-read fixes | Content issues cleared; remaining blockers were one generated-doc placeholder (then quoted) and the host-blocked NIH link; F-016. |
| 2026-12-01 | Test Genie unit run `20261201-115748-437f8237` | Passed after reverting the Vitest major upgrade that dropped coverage below the committed floor. |
| 2026-12-01 | Test Genie comprehensive run `20261201-122050-8a72b944` | 23/30 passed; four failed, one skipped, two not evaluated. Workflow requires BAS account; security retains pinned-snapshot detections; two provider phases unavailable; experience runtime and credential-leak proof not evaluated. |
| 2026-12-01 | `quality-health audit run nutrition-planner --json`, `storage-manager validate scenario nutrition-planner --json`, `storage-manager validate prove-isolation nutrition-planner --json`, `proto-health validate scenario nutrition-planner --json` | Quality, storage, isolation and proto validations pass; proto shows four exact V1 compatibility warnings and remaining provider/adoption advisories. |

## Final report (R30)

Filled in at done: (1) what changed and why, by user journey; (2) capabilities
preserved and migrations performed; (3) requirement and acceptance status with
commands and results; (4) desktop and phone screenshots in both appearances and
nonideal media states; (5) assets created, provenance, optimization, remaining art
gaps; (6) adapters tested against real services versus simulated fixtures; (7) how
to run, seed an isolated demo, configure optional providers, and verify; (8) known
limitations and exact unresolved blockers.

### 2026-12-08 — Active profile snack-slot recovery and live save

- Changed: fixed meal-slot parsing to preserve the already-saved snack preference; existing-plan regeneration now adds configured slots absent from the saved week while retaining its current assignments. Added the Snack label. Corrected the stale-week banner so it no longer asks for height when the problem is missing saved nutrition assessment. Applied the 28-slot week to the live local account at revision 5.
- Verified: profile Connect read returned age 30, male, 81.6 kg, 177.8 cm, active, and all four slots; live `GetPlan` returned 28 assignments (7 breakfast, 7 lunch, 7 dinner, 7 snack); `pnpm type-check` passed; `pnpm build` passed and updated `http://localhost:20002`; `/tmp/nooch-week-snack-saved.png` captures the served week.
- Remaining: preview fitness reports incomplete nutrition on every day, with substantial energy, choline, vitamin D and iodine gaps. Saved `GetPlan` drops `nutritionFit`, so the UI cannot yet show an accountable assessment on the saved schedule. The live grid still has many placeholder cards and some poor thumbnails; catalog is 28 active meals, not 101 qualifying meals.
- Unverified: phone layout, grocery derivation for the newly saved 28-slot schedule, saved-plan nutrition reassessment, exact-dish reviewed image coverage, and 101-meal qualification.

### 2026-12-08 — Saved-plan profile nutrition and visible week media

- Changed: saved plan revision 5 contains 28 assignments (seven per slot, including snack). Enlarged desktop week thumbnails from 42px to 64px and removed clipped caption/credit overlays from compact decorative tiles; full-size recipe pages retain attribution. Added a read-time saved-plan nutrition fit calculation in the API so assessments can be recomputed against current recipe and target evidence.
- Verified: served `/week` capture `/tmp/nooch-week-live-clean-art.png` shows the full 28-slot week and clean food tiles on six meals; `GetPlan` returned revision 5 and 28 assignments; grocery preview returned 31 ingredient lines with unknown pantry stock and prices. UI type-check and build passed; `go build ./handlers/planning` passed.
- Remaining: nutrition fit on the 28-slot preview is incomplete across all seven days; no purchased-grocery readiness claim. 28 active meals remain below the 101-meal floor, and most cards still have placeholders. Image Tools model discovery failed on identity refresh, so no generated artwork was produced. The direct API restart was attempted through `vrooli scenario restart nutrition-planner` but the CLI freshness refresh failed before dispatch (`another refresh holds the build lock: context deadline exceeded`); the new GetPlan assessment code is not yet live.
- Unverified: phone screenshot, API behavior after supported restart, saved plan nutrition assessment and groceries after that restart, exact-recipe artwork count, 101-meal qualification, and spend ledger total.

### 2026-12-08 — Default week nutrition visibility

- Changed: the default Meals view now loads the existing `GetCoverage` assessment for the saved plan and presents seven compact daily cards with actual energy, protein, and nutrient attention counts. The link opens the full Nutrition review. Added responsive card styling after a live screenshot revealed the initial unstyled layout.
- Verified: direct saved-plan coverage returned seven dates using the configured 3,137 kcal target; the daily results visibly report gaps (for example, Dec 8: 2,403.8 kcal, protein 131.6 g against 97.9–130.6 g, 22 nutrient targets needing attention). `pnpm type-check` and production `pnpm build` passed. Live capture: `/tmp/nooch-week-live-nutrition.png`.
- Remaining: assessment itself correctly shows the current saved week is nutritionally incomplete. Catalog remains 28 active meals and only six week-card meals show images; grocery amounts still lack pantry/package/price reconciliation.
- Unverified: generated exact-dish artwork, 101 qualifying meals, phone layout, complete grocery readiness, and the API read-time nutrition fit change (restart still needs the supported root CLI refresh path).

### 2026-12-08 — Saved-week grocery demand extraction

- Changed: exported a reviewable CSV from the live plan's `GetShoppingPreview` so the current 7-day demand can be inspected outside the app while grocery readiness work continues.
- Verified: live workspace `7f854087-203a-43cb-8f88-c7b3793f1047`, plan revision 5, Dec 8–14 returned 31 ingredient lines; `/tmp/nooch-grocery-list-2026-12-08.csv` contains those planned quantities. All 31 rows report pantry stock, package count, and price as unknown.
- Remaining: nutrition coverage is still incomplete; ingredient amounts need conversion and reconciliation against configured kitchen inventory and actual package sizes before this can be called a final buy list.
- Unverified: image generation remains unavailable through the owner CLI because the Image Tools model-resolution handler's host-inventory subprocess hit the stale root CLI refresh timeout (confirmed in `~/.vrooli/logs/scenarios/image-tools/vrooli.develop.image-tools.start-api.log`). No image generation job was submitted.

### 2026-12-08 — Grocery review nutrition warning

- Changed: week-scoped Groceries now recomputes saved-plan coverage and shows a warning before the shopping list when targets need attention, with a direct link to the full Nutrition review. If coverage cannot load, it says to review the plan before shopping.
- Verified: `pnpm type-check` and production `pnpm build` passed. Live screenshot `/tmp/nooch-groceries-nutrition-warning.png` shows the warning for 7/7 days and the current 31-item list. Live `RecipeService/ListRecipes` returned 29 recipes: 26 plant tagged and 22 ready.
- Remaining: this week's nutrition remains incomplete and every shopping row still has unknown pantry/package/price values. The catalog is below the 101 vegan-meal floor.
- Unverified: after rebuilding Image Tools CLI, installed local model inventory can be read; a pinned `imported-sd15`, local-only, zero-cost generation attempt was rejected at `/health` with `identity_refresh_unavailable` before submission. No generation job or image was created.
