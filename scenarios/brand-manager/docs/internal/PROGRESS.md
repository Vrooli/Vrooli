# Progress — Brand Manager

Historical evidence describes the product at the date recorded. See the [architecture](../concepts/ARCHITECTURE.md) for the current surfaces.

## Progress Log

| Date | Author | Status | Summary |
|---|---|---|---|
| 2026-06-27 | rebuild | done | **Regenerated from `react-vite`** (clean `--force`); fixed cli-core/binaryfetch/maturity-go go.mod replaces; fixed two template UI bugs in-tree (react-router v7 future flags + duplicate `landmark-unique` nav label) → 160 UI tests green. Rewrote PRD (one-scenario framing, dropped scenario-auditor OT-P0-006 + Lighthouse, recast validation as the test-genie `branding` phase). Authored 11 requirements modules (`requirements validate` + `lint-prd` green). Declared `ollama`/`openrouter` resources (deps health L5). Wrote DOMAINS/DECISIONS/PROBLEMS. |
| 2026-06-27 | rebuild | done | **Phase 3 — branding validation as a test-genie phase (headline).** Added `FINDING_SOURCE_BRANDING=15` + `brand-manager/v1/validation` native proto. Lifted `contrast/` (WCAG, self-contained) into `api/internal/contrast/`. Built `api/internal/validation/` rules engine (has-display-name/color-system/typography/logo/favicon/wcag-aa-contrast/brand-markers-applied) + `.vrooli/maturity.json` ladder (L0–L5) + create-only idempotent color-system fixer. Served `ScenarioValidationService` via `handlers/validation/` (mounted in main.go). Registered the `branding` delegated phase in test-genie catalog + all anti-drift surfaces (dimensions.json source/phase maps + new `branding` dimension, testdata fixtures, testing.schema.json, doc, guard maps). Proven e2e over Connect: PASS/FAIL gating, PreviewFix dry-run, ApplyFix round-trip clears findings. |
| 2026-07-07 | Codex | done | Added `theme-color-design-token`, a detect-only rule comparing meta/manifest theme colors with the root `DESIGN.md` surface token, including a documented override marker for intentional divergence. |
| 2026-11-24 | PT5 | done | Reconciled the stale rebuild register premise: current Connect handlers and focused tests exist for the seven named authoring domains, and requirement statuses are mixed. Kept the broader comprehensive-validation finding open; no current comprehensive run is claimed. |
| 2026-12-08 | Experience Engineering | done | Fixed the App Monitor proxy root route by setting the production router basename from `getProxyInfo()?.primary?.path || "/"`. Mounted RCL `BaseStyles` so AppShell receives the shared 44px tap-target token. Supported Make start is healthy; served 390×844 replay shows four 97.5px-wide, 64px-high tabs, ten 44px menu destinations, no horizontal overflow, and a working Settings route. Content-minimized evidence: `~/.vrooli/research/topics/experience-engineering/runs/rcl-first-experiment-20261207/evidence/ex7-brand-manager-phone-nav-20261208/case.json`. |
| 2026-12-31 | Codex | done | Migrated 12 brands, 48 versions and 140 candidate records. Reconciled original and copied table hashes and verified 756 study files. Replayed an interrupted import and reduced the race-instrumented migration rehearsal to 4.09 seconds. Evidence in `.vrooli/work/brand-manager-redesign/managed-store-verification.json`. |
| 2026-12-31 | Codex | done | Restored legacy slug lookup, distinguished palette-only imports from delivered marks and preserved built-in backgrounds for complete artwork. Chromium pixel sampling confirmed Personal Planner's original SVG already contains its navy background. |
| 2026-12-31 | Codex | done | Added per-document revisions and conditional brand and settings writes. Verified concurrent saves, archive and undo, and stale CLI input with an isolated API. |
| 2026-12-31 | Codex | done | Added revision-aware recovery for interrupted draft writes and shared validation of field locks. Verified that replay preserves a later draft at the same approval number. |
| 2026-12-31 | Codex | done | Moved candidate promotion, the brand mark and its snapshot into one transaction. A forced history error preserved the previous selection. Repeating a successful selection kept its original version. |
| 2026-12-31 | Codex | done | Separated guide formats and artwork analysis from view code. Added browser checks for read-only discovery, editor recovery, stale saves and link repair. The branding contract exercises the CLI and Test Genie consumer against disposable apps. |

## Cross-references

- [`PROBLEMS.md`](PROBLEMS.md) — known issues, tech debt, and deferred work
- [`DECISIONS.md`](DECISIONS.md) — durable decisions and tradeoffs
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — system map
