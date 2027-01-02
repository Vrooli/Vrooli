# Problems — Nutrition Planner

Persistent register of known issues, tech debt, and deferred work
specific to **this** scenario. Future agents read this file to avoid
re-discovering the same constraint.

Entries are appended as they appear, so they are not rediscovered.

## What belongs here

- **Known bugs** that are real but not yet worth fixing
- **Tech debt** — workarounds that need a real fix later
- **Deferred work** — features descoped from a phase, with the reason
- **Architecture drift** — code/docs/tests that no longer line up with
  the intended capability map or boundary model
- **Constraints discovered the hard way** that aren't visible from
  the code (e.g., "this resource needs warm-up before the first call;
  see commit X")

## What does NOT belong here

- **Generic template issues** — those go in
  [`../guides/troubleshooting.md`](../guides/troubleshooting.md)
- **Open feature requests** — track those in PRD operational targets
- **Code comments** — if the constraint is local to one file, a
  comment there is more discoverable
- **Test failures** — fix them, don't document them

## Entry template

Use this shape so entries are scannable. Append newest at the bottom.

```markdown
### YYYY-MM-DD — short title

**Symptom:** What goes wrong, observable from outside the system.

**Root cause:** What actually causes it (or "unknown" if not yet diagnosed).

**Workaround:** What to do today to keep moving.

**Real fix:** What needs to happen for this entry to be deleted.

**Owner:** Who should drive the fix (or "unassigned").

**Refs:** Code paths, related issues, prior commits.
```

## Entries
### 2026-12-03 — Historical bundled-image provenance remains incomplete

**Symptom:** Fourteen checked-in WebP renditions are attributed to ImageGen, but most have no verifiable per-image prompt, model version, reference hashes, or reported cost. Those fields are explicitly marked unknown. New in-app jobs pin the rendered prompt and JSON theme snapshot. Generated artwork and retained recipe-import source images use local content-addressed DataDir blobs.

**Root cause:** Historical image-generation receipts were not retained. Structured JSON transfer intentionally omits image bytes; the complete stopped-service full backup includes SQLite, DataDir, and ConfigDir with a per-file integrity manifest.

**Workaround:** Use `scripts/full-backup.py` for complete local recovery and treat JSON transfer as structured-data portability only. New artwork uses Image Tools' local-only typed API; Nooch does not call AI Gateway directly or store provider credentials.

**Real fix:** Recover historical bundled-image provenance only from verifiable receipts; keep unrecoverable fields explicitly unknown. No multi-user auth or workspace privacy layer is in scope for this single-person local app.

**Owner:** nutrition-planner.

**Refs:** `ui/src/features/media/starterArtwork.ts`, `api/internal/artwork/prompt_config.go`, `api/internal/assistance/import_store.go`, `api/internal/portability/history.go`, `api/internal/portability/export.go`, `scripts/full-backup.py`, `docs/concepts/DATA.md`, `docs/concepts/MEDIA.md`, `.vrooli/service.json`.

### RESOLVED 2026-12-04 — Multiple legacy local datasets need a recovery path

**Symptom:** After upgrade, the API serves only the newest non-demo dataset. Records in additional preexisting personal datasets remain in SQLite but cannot be reached through normal UI or CLI operations.

**Root cause:** The single-person product deliberately removes dataset selection, while prior installs could create multiple local workspaces. Startup preserves their rows and migrates their owner identities, but does not merge datasets whose plans, profiles, and dated histories may conflict.

**Resolution:** Normal API operations remain bound to one local dataset. After a full backup, the operator can select a preserved local dataset for recovery through `<ConfigDir>/active-dataset.json`, restart, and inspect/export it through normal app flows. No dataset merge or deletion occurs.

**Verification:** `TestLocalRecoverySelectionOpensOnlyTheRequestedExistingDataset`, `TestLoadActiveDatasetIDIsStrictAndOptional`, and the recovery instructions in [RUNBOOK.md](../operations/RUNBOOK.md#backup-and-restore). Full-install backup still supplies exact database and media restoration.

**Owner:** nutrition-planner.

**Refs:** `api/internal/workspace/active_dataset_config.go`, `api/internal/workspace/service.go`, `api/main.go`, `docs/concepts/DATA.md`, `docs/operations/RUNBOOK.md`.

### 2026-09-18 — PRD was authored directly, not through the business-health wizard

> **Status 2026-09-22:** still accurate; direct authoring was repeated for the v2.0 redesign (D-025).

**Symptom:** `PRD.md` is conformant and scenario-specific, but it was not produced by the canonical `business-health wizard` path that `docs/START-HERE.md` Gate 1 prescribes. The registry was authored directly from the PRD instead (`vrooli scenario requirements validate nutrition-planner` passes with the `requirements_registry` capability at L3).

**Root cause:** The PRD, requirements registry, concepts, and experience contract were written from the canonical product specification as one deliberate documentation/planning step rather than through the wizard interview. This is a **process divergence, not a product defect**; the resulting PRD validates, carries real `OT-P0/P1/P2` targets, and every target has at least one requirement.

**Workaround:** Treat `PRD.md` and the direct registry as authoritative. Keep them reconciled with `business-health validate scenario nutrition-planner --json` and `vrooli scenario requirements validate nutrition-planner --json`.

**Real fix:** Decide whether direct authoring remains the convention for PRD-spec-driven scenarios or whether to reconcile through `business-health wizard` / `business-health fix preview/apply`; record the decision in `docs/internal/DECISIONS.md`. No registry action is outstanding — the starter `requirements/01-foundation/` module has been removed.

**Owner:** unassigned (next implementation/orientation agent).

**Refs:** `PRD.md`, `requirements/index.json`, `requirements/README.md`, `docs/START-HERE.md` Gates 1–2.

### 2026-09-18 — Historical scaffold orientation gaps

> **Status 2026-11-30:** `make orient` reports 8 of 9 complete, with `design-language` next. The baseline below is retained as historical context.

**Symptom:** The scaffold starts, reports status, and passes the generated lifecycle test (Gate 0 / `scaffold-health`). The following orientation steps remain unsatisfied: `design-language` (the home placeholder and `DESIGN.md` rationale are untouched), `first-real-vertical-slice` (no real product domain), and `example-domain-removed`.

**Root cause:** Documentation work ran ahead of implementation. Replacing the home placeholder and building a real domain are implementation tasks, not doc tasks, and were intentionally not attempted.

**Workaround:** Use `make orient` as the current progress check. Read the documentation set as intent; read the code as the actual, still-scaffold state.

**Real fix:** Complete Gate 5 (design decision / home placeholder) and Gate 6 (first real vertical slice), then Gate 7 (`template-manager detemplate`). Do not flip `docs/manifest.json` maturity values to reflect implementation that does not exist.

**Owner:** unassigned (next implementation agent).

**Refs:** `.vrooli/orientation.json` step ids `scaffold-health`, `design-language`, `first-real-vertical-slice`, `example-domain-removed`, `progress-handoff`; `docs/concepts/EXPERIENCE.md`, `ui/src/pages/DashboardPage.tsx`.

### 2026-09-18 — Historical `notes` example domain

> **Status 2026-11-30:** The current endpoint and CLI registries expose Nutrition Planner domains. The example-domain removal gate is complete in `make orient`. The September redesign plan records the original cleanup.

**Symptom:** The `notes` domain still exists across proto, API, CLI, UI, schema, and docs (fenced with `EXAMPLE-DOMAIN` markers), and its page remains in `experience/index.json`. It carries placeholder data and is not product scope.

**Root cause:** The template ships one worked vertical slice to copy, then delete. It is removed by `template-manager detemplate nutrition-planner` only after a real domain is green (Gate 7), which has not happened.

**Workaround:** Treat every `notes` surface as reference only; do not extend it, and do not let its schema or UI patterns be mistaken for the product's domain model.

**Real fix:** Build the first real product domain beside it, prove that domain green across API/CLI/UI, then run `template-manager detemplate nutrition-planner` and confirm the `example-domain-removed` gate passes.

**Owner:** unassigned (next implementation agent).

**Refs:** `docs/START-HERE.md` Gates 6–7; `docs/concepts/DOMAINS.md`; `docs/concepts/DATA.md`; `experience/index.json`.

### 2026-09-18 — Historical scaffold reference documentation

> **Status 2026-11-30:** The [API reference](../reference/api-endpoints.md) and [CLI reference](../reference/cli-commands.md) describe the current scenario and link to their machine-readable registries. Later documentation checks are recorded in [`PROGRESS.md`](PROGRESS.md).

**Symptom:** `docs/reference/api-endpoints.md` and `docs/reference/cli-commands.md` document the example `notes` domain (correct for the current code) but their headings do not match the `docs/manifest.json` contract (`Notes (CRUD reference)` and `Scenario commands — notes (CRUD reference)`). Those two required headings are therefore unsatisfied.

**Root cause:** The reference docs are generated from the scaffold's example domain, and the manifest's required-heading expectations drifted from the generated heading text. Both are inherited template artifacts, not product decisions.

**Workaround:** Treat the reference docs as accurate to the current code and leave the heading mismatch until the first real domain replaces `notes`.

**Real fix:** Build the first real domain (Gate 6), run `template-manager detemplate`, then regenerate `.vrooli/endpoints.json`, `docs/reference/api-endpoints.md`, and `docs/reference/cli-commands.md` and reconcile their headings with the manifest in one pass.

**Owner:** unassigned (next implementation agent).

**Refs:** `docs/manifest.json` reference section; `docs/reference/api-endpoints.md`; `docs/reference/cli-commands.md`; `docs/START-HERE.md` Gates 6–7.

### 2026-09-18 — Baseline comprehensive test run fails on inherited scaffold debt (docs phase included)

> **Status 2026-09-22: superseded** by the runs in the evidence index of [`REDESIGN_LEDGER.md`](REDESIGN_LEDGER.md).

**Symptom:** `test-genie execute nutrition-planner` (default preset, 27 phases; run `20260918-145731-c1c08d4f`) returns FAIL. Passing phases include `structure`, `api`, `architecture`, `quality`, `performance`, `business`, `experience`, `tidiness`, `security`, `programs`, `proto`, `branding`, `templates`, `code-facts`, and both code-graph phases. Failing phases: `portability`, `contracts`, `ui-health`, `dependencies`, `docs`, `unit`, `storage`, `workflow`, `measures`, `skill-set`.

**Root cause:** The failures are inherited scaffold/template conditions, not this documentation milestone. Examples: `ui-health` blocks on `standard_shell_ownership` / `standard_component_adoption_contracts` (the home placeholder has not been replaced and the shell has not been configured — intended Gate 5 work); `contracts` on `binding.scalar_bound_to_message`; `storage` on `STORAGE_ACCOUNTABILITY_UNDECLARED`; `unit` on `TEST_MISCONFIGURATION`; `docs` on `broken_command_snippet` in `bas/README.md` and `docs/QUICKSTART.md` plus `broken_marked_ref` in template guides and reference docs; `branding`, `portability`, `dependencies`, `workflow`, `measures`, and `skill-set` carry their own template debt.

**Workaround:** None required for the documentation milestone; none of the failing findings point at `PRD.md`, `requirements/`, `docs/concepts/`, `docs/business/`, `docs/operations/`, `docs/internal/`, or `experience/`. Validate the documentation contract directly with `business-health validate scenario nutrition-planner`, `vrooli scenario requirements validate nutrition-planner`, `experience-manager spec validate nutrition-planner`, and `knowledge-observatory docs audit nutrition-planner`.

**Real fix:** Address each inherited finding as part of the implementation milestones: Gate 5 for ui-health/design, Gate 6 for contracts/storage/unit, and the template-owned reference/snippet debt as the scaffold is replaced. The remaining `docs` reference debt (12 markers in `docs/guides/choosing-ui.md`, `docs/guides/troubleshooting.md`, `docs/reference/cli-commands.md`, `docs/reference/component-library-gaps.md`, and `docs/reference/configuration.md`) is fleet-wide: the `path:` markers resolve at repository root while the auditor resolves them scenario-relative, and mature scenarios carry the same pattern.

**Owner:** unassigned (next implementation agent).

**Refs:** test-genie run `20260918-145731-c1c08d4f`; `docs/START-HERE.md` Gates 5–7; `knowledge-observatory docs audit nutrition-planner --json`.

### 2026-09-22 — Historical audit of the original release blocker

> **Status 2026-11-30:** The anonymous synthetic serving workspace has a saved week, and isolated Chromium runs exercise plan save and reload, groceries, cooking, and stock recovery. Exact-build receipts and the remaining selected-design and integration gates are in [`PROGRESS.md`](PROGRESS.md).

**Symptom (historical audit, 2026-09-22):** Every workspace RPC returned `401 unauthenticated`, the live database had 29 tables and zero rows, a fresh workspace hit profile/plan/swap Internal errors, Today and Week overwrote each other's plan, ~1.1k lines of domain logic were reachable only from tests, and the UI lacked redesign surfaces. This is historical evidence, not a current runtime measurement; the redesign remains incomplete.

**Root cause:** The scenario declares no authentication profile, so no principal reaches the handlers (B1); remaining defects and their statuses are listed in [`REDESIGN_PLAN.md`](REDESIGN_PLAN.md) §3.2. Earlier progress entries recorded code that compiled and unit-tested, not behaviour that ran.

**Workaround:** None for users. Do not treat the 2026-09-18 "implemented" entries in [`PROGRESS.md`](PROGRESS.md) or the archived plan's "done" phases as evidence (D-035).

**Real fix:** Execute the redesign goal ([`REDESIGN_GOAL.md`](REDESIGN_GOAL.md)) starting with milestone D0 in [`REDESIGN_PLAN.md`](REDESIGN_PLAN.md) §5; delete this entry when D0's exit proof and the redesign's definition of done are recorded in [`REDESIGN_LEDGER.md`](REDESIGN_LEDGER.md).

**Rung record (`scenario-work-ladder`, 2026-09-22):**
- **W0 contract** — repaired: `PRD.md` regenerated for the v2.0 redesign against the operator-supplied specification and mockups (D-025). `business-health validate` reports the contract shape clean.
- **W1 obligations** — repaired in the same change: requirement modules updated and 20–29 added so every operational target has requirements.
- **W2 evidence** — broken: zero validation refs to real tests; every status is `planned`. This is the rung the redesign goal must raise, surface by surface, through `[REQ:ID]`-tagged tests.
- **W3 implementation** — broken at the foundation (B1–B14) and absent for most redesign surfaces.

**Owner:** the redesign goal.

**Refs:** [`REDESIGN_PLAN.md`](REDESIGN_PLAN.md) §3; audit of 2026-09-22 summarized there; `api/main.go`, `.vrooli/service.json`, `api/internal/profile/sqlite.go`, `api/internal/planning/`, `ui/src/features/`.

**Owner updates 2026-11-24:** B2 maps missing profiles to `ErrNotFound`; B6 uses the REST diagnostics route; B9 decodes identical JSON list columns independently. The new B9 regression failed before the fix (`active=[]`, `excluded=["shared"]`) and now passes. Focused profile and profile-handler Go suites pass. These close only B2, B6, and B9; the broader redesign remains open and has not been re-audited. See [`REDESIGN_PLAN.md`](REDESIGN_PLAN.md) §3.2 and [`PROGRESS.md`](PROGRESS.md).

### 2026-09-22 — Requirements sync promotes ref-less validations from a phase-level pass

**Symptom:** After the comprehensive Test Genie run `20260922-205742-7edb0e18`, 93 requirements became `complete`, 143 validation entries became `implemented`, and six PRD targets were checked, although no test references any requirement and the app does not work.

**Root cause:** test-genie's requirement matcher (`scenarios/test-genie/api/internal/requirements/enrichment/matcher.go`, `matchByPhase`) folds the phase-level `__phase__<phase>` record and every record without a requirement id into the candidates for any validation that declares that phase. The schema makes `phase` mandatory and `ref` optional, so every ref-less validation inherits its phase's overall pass.

**Workaround:** Statuses reverted to `planned` and PRD boxes cleared; auto-sync disabled for every module (D-037).

**Real fix:** test-genie must require per-requirement evidence (a `ref` whose test carries `[REQ:<ID>]`, a manual attestation, or a record naming the requirement) before promoting a validation. Here, re-enable sync per module once its validations carry real refs. Delete this entry when both hold.

**Owner:** test-genie (scenario-qa bug `knw-1790111426711964967`); the redesign goal for the per-module re-enable.

**Refs:** D-037; [`REDESIGN_LEDGER.md`](REDESIGN_LEDGER.md) F-015.

**Update 2026-12-01**. Test Genie's `TestMatcherDoesNotUsePhaseVerdictAsIndividualTestResult` and `TestEnricherHonorsIndexAutoSyncOptOut` passed. The current matcher requires evidence for the individual test. The Nooch index still opts out of automatic promotion. The requirements validator passed and reported that the aggregate snapshot predates the latest unit run. The timer and offline grocery modules point to the scoped regressions that ran for this release.

### 2026-10-22 - Applied public icons are still template placeholders

Operator observed a gray Nooch card on TV. Applied icon-192.png is 591 bytes, SHA256 8a251d975c3484cfc7d6eebb35b2e28360f6f4cdcf18502d2f642b73aad7b602; logo.svg explicitly says Placeholder logo. Running UI serves the same PNG. No approved Nooch mark found in Brand Manager; AppShell uses text wordmark. Portal suppresses explicit template artwork and uses a wordmark card. Owner: nutrition-planner branding through Brand Manager. Apply an approved mark through that owner. The operator chose the existing Nooch wordmark for now in the active conversation. This is a known-owner branding gap, not a native decoding fault.

### 2026-12-09 - E2E observation gaps after repaired Today phone case

The Today phone case previously passed with its assertion disconnected; the missing edge is repaired and a final 100 percent run records both navigation and assertion success. The current case still asserts only that the Today heading is visible. Its browser artifact retains navigation duration, screenshot dimensions and network responses, but no console-error observations. Workflow Health also reports current target build identity as unknown when freshness is unavailable. Extend ordinary journeys to check user-visible next actions and retain console/runtime state alongside network and timing evidence before treating the observer suite as adequate for cross-page regressions.
## Architecture Drift

Use this section for deferred findings from `architecture-lenses`.
Do not create a standalone architecture-audit report unless the work is
a migration handoff with a planned retirement path back into
`ARCHITECTURE.md`, `SEAMS.md`, or this file.

| Area | Drift | Maturity Impact | Real Fix |
|---|---|---|---|
| Documentation and implementation | The September baseline remains in the [redesign plan](REDESIGN_PLAN.md). Current behavior and build evidence are recorded in the [progress log](PROGRESS.md). | Acceptance depends on the recorded scope and serving artifact of each run. | Link remaining gaps to a current failed or incomplete gate. |
| Selected designs | The December 1 serving receipts show the first full day above phone navigation in Week Nutrition and Time & cost at 320, 360 and 390 px. The progress log records the evidence and remaining state-specific gaps. | Full selected-state acceptance remains open. | Follow the [visual acceptance contract](../reference/selected-2026-10-03/VISUAL-ACCEPTANCE.md) for each remaining state and appearance. |
| Experience evidence | The runtime journeys use synthetic workspaces. Comprehensive run `20261201-061811-6b9b5c89` returned an authenticated Browser Automation Studio account requirement for all seven workflows. | Scope-specific mounted receipts establish the covered journeys. The formal provider phase remains open. | Qualify the managed phase with its supported account and bind requirement evidence per journey. |

### Comprehensive certification findings from December 1

Test Genie run `20261201-061811-6b9b5c89` passed unit, storage, portability, performance, business and experience-contract. The terminal verdict is `FAIL`. The phase receipt distinguishes failed, unavailable, skipped, and not-evaluated evidence. Use the Test Genie run ID for the original receipts and `/tmp/nooch-release-gates/acceptance-crosswalk.md` for case-level coverage.

- Documentation reported 198 frozen research or approved design reference findings. Active documentation repairs passed the separate link, heading, and CLI checks. The provider still scans the archival paths. A provenance-aware review needs to keep the live visual acceptance index in scope. [Documentation triage](/tmp/nooch-release-gates/docs-repair/REPORT.md)
- The security recheck eliminated the active planner finding. It found 30 candidate secret detections in the frozen design snapshot and one deterministic random-number finding in an ignored historical research capture. On 2026-12-04, the operator authorized removing volatile image URL query credentials from the local snapshot while retaining its document structure; the handoff manifest now records the redaction and updated SHA-256. The historical run's finding remains accurate for its original tree digest. [Redacted security evidence](/tmp/nooch-release-gates/security-repair/REPORT.md)
- Corrected Calendar and Artwork REST payload declarations removed three protobuf errors. Three protobuf placement findings concern already published V1 names. `PreparedCoverageGroup` belongs in a shared domain at a compatible versioned boundary. The Catalog and curated recipe types expose their existing domain owners. [Protobuf compatibility findings](/tmp/nooch-release-gates/proto-repair/REPORT.md)
- Program Runtime's empty portfolio aggregate returned a nullable sum. The owner query now returns zero counts and the mounted provider passed Nooch validation. The live provider still needs the repaired build. [Program Runtime repair](/tmp/nooch-release-gates/programs-repair/REPORT.md)
- The comprehensive catalog admitted the Landing Page Business Suite Stripe phase for Nooch. Its receipt reported 12 test catalog verification reads, zero catalog changes, and unknown payment outcomes. The owner descriptor and service now enforce phase scope in source. The existing running Test Genie loaded the earlier descriptor. [Redacted phase receipt](/tmp/nooch-release-gates/stripe-nonowner-receipt.json) · [Source applicability regression](/tmp/nooch-release-gates/stripe-descriptor-tests.log)

### Refreshed comprehensive validation — 2026-12-01

Fresh Test Genie run `20261201-122050-8a72b944` used the current 30-phase catalog after the Test Genie lifecycle refresh. **23 passed, four failed, one skipped, and two were not evaluated.** Unit, dependencies, quality, docs, performance, business, experience-contract, storage, programs, proto, AI conformance, branding, and the other local gates passed. The LPBS Stripe phase was correctly `not_applicable` for Nooch.

- `workflow` failed seven BAS cases because workflow execution requires an authenticated BAS account. The execution receipt is `effbc2ab-b882-4a8a-abda-5b0f8cbd57ee`; no account was added or configured.
- `security` was failed in this 2026-12-01 run with 30 redacted Gitleaks matches in the then hash-pinned `docs/reference/selected-2026-10-03/selected-dossier-native-snapshot.json:1`, 12 advisory warnings, and 184 informational findings. On 2026-12-04 the operator authorized redacting expired and credential-bearing image URL query parameters; the snapshot's updated hash and retained structure are recorded in `nooch-selected-handoff-manifest.json`. Gitleaks scanning remains active.
- `channel-conformance` and `launch-video-media` are provider-unavailable. `experience` and `credential-leak-proof` are not evaluated because runtime evidence depends on BAS. Static UI health now has zero errors for the repaired API-base resolver and Week Prep shell findings; its full run records 155 warnings and 174 infos.
- Architecture was skipped. The refreshed run’s exact terminal summary is retained at `/tmp/nooch-final2-findings.json`; per-phase artifacts remain cataloged by run ID.

The targeted changes and current run are recorded in [`PROGRESS.md`](PROGRESS.md). No Nooch server restart, deployment, public/demo database mutation, provider installation, or provider configuration occurred. The selected visual matrix, production artwork, personal timed baseline, and required provider receipts remain open.


### 2026-12-01 — Cooking timers across tabs and reconnects

Two tabs announced one untouched deadline. Pausing, resetting, or dismissing a timer in one tab left the second tab counting toward the old deadline. Its dismissal returned HTTP 409 and preserved the authoritative revision. After reconnect and focus, the second tab made no session read during the 2.5-second observation and still showed the stale elapsed state. Reload restored the saved timer. The failed offline Pause was never replayed.

Qualification requires an authoritative refresh across tabs and on reconnect, a single in-app expiry announcement for a deadline, and explicit recovery from a stale action. The six-case reproducer used the December 1 UI candidate and the previous serving API in disposable SQLite. Evidence is in `/tmp/nooch-timer-recovery/REPORT.md` and Vrooli Memory observations `669f50ab-b056-4a8f-b1de-e0085c966a96` and `5a9569b8-8bd4-471e-a064-1ca5be5ea256`.

The December 1 serving build repaired the illustrated failures. Nine disposable Chromium runs verified one durable expiry and announcement, sibling timer changes, stale-write refresh, unchanged-base offline replay, changed-base review, and clock-jump recovery. The running UI and API hashes are in [the progress log](PROGRESS.md). Browser evidence and the clock policy are in `/tmp/nooch-offline-shopping/REPORT.md` and [`FLOWS.md`](../concepts/FLOWS.md).

## Current-state clarification

The superseded 2026-09-18 scaffold implementation entry was retired on 2026-11-24 because its status already pointed to the fuller 2026-09-22 audit above. Its historical state remains in `PROGRESS.md` and `REDESIGN_PLAN.md` §3; this does not close the redesign entry.

### 2026-09-18 — Historical scaffold entries require supersession context

**Symptom:** Earlier entries in this file state that implementation had not started and that the notes example remained present. Those statements describe the documentation handoff state, not the current worktree.

**Root cause:** The implementation progressed substantially after the entries were authored, but the persistent problem register intentionally keeps historical entries unchanged.

**Workaround:** Read the current code, `PROGRESS.md`, and the active plan evidence as authoritative for present implementation state.

**Real fix:** Retire or annotate historical entries when the scenario’s documentation lifecycle permits a consolidated problem-register cleanup; do not use them as current product claims.

**Update 2026-09-22:** Superseded by the 2026-09-22 entry above; the active Plan Manager execution referenced below belonged to a plan that is now archived (D-026).

**Owner:** nutrition-planner implementation

**Refs:** `PROGRESS.md`, active Plan Manager execution `27e8a38e-18d9-47c4-9bd9-d5925c91c002`.

## Cross-references

- [`PROGRESS.md`](PROGRESS.md) — lifecycle log (forward-looking)
- [`DECISIONS.md`](DECISIONS.md) — durable decisions and tradeoffs
- [`SEAMS.md`](SEAMS.md) — boundary registry (load-bearing for tests)
- [`TESTING.md`](TESTING.md) — test patterns
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — generic-template issues
- [`../reference/product-specification.md`](../reference/product-specification.md) — canonical product/implementation specification


## Work ladder — 2026-10-13 startup reconciliation

- Rung: W3, localized startup defect with established expected behavior. Existing populated databases must reach declared additive schema without data loss before API startup records its native schema version.
- Evidence: extended `TestInitializeDatabaseUpgradesPopulatedPredecessorAndReopensIdempotently` reproduced startup refusal for six inventory evidence columns and three profile equipment columns on a populated predecessor. The failure was in `internal/modules/registry.go`'s read-only `VerifyDeclaredColumns`, before repository-local repairs could run; the earlier Claude report's `database/system.go` path was imprecise.
- Repair: native bootstrap now calls the existing shared `api-core/database.ReconcileDeclaredColumns` after native plan migration and before recording `PRAGMA user_version`. Domain schema declarations remain the authority; no new migration engine or domain-column list was added. The shared substrate refuses unsafe additions and preserves its read-only verification API.
- Verified: Proto `make verify-committed-gen` passed. Both native initialization regressions passed; the predecessor test verifies inventory amount, profile revision/appliances/draft, plan and recipe history, declared defaults, repeat initialization and on-disk reopening. Shared additive repair, read-only verification, unaddable-column refusal and constraint-string tests passed (four selected tests plus subcases).
- Scenario phases: run `20261013-182448-2ab26407` completed at 2026-10-13T18:26:31Z, unit PASS / storage FAIL. Nine storage errors and three warnings remain; full evidence is in `docs/internal/delivery-operations/2026-10-12/sources/execution-evidence/2026-10-13/nooch-unit-storage-findings.json`. No certification or destructive browser workflow is authorized by this failed gate.
- Remaining: storage qualification, qualified serving adoption, existing-owner acknowledgment and original-consumer startup recovery. Product E30, connected identity, exact-build selected-design/visual and backup–upgrade–restore acceptance remain separate.
- Tracking: scenario-qa `knw-1791815963552476308`; owner feedback `SUP-FOLLOWUP-20261013`. This is source/test qualification, not whole-product acceptance.
- Guidance discrepancy: storage-steer §5 still describes EnsureSchemas as incapable of additive column repair; the current shared owner implementation explicitly provides additive reconciliation. This repair reuses that substrate and introduces no schema changes, credentials, destructive operations or one-off product-data migration.

- Storage-validator tracking: `knw-1791916274834471865` (qualified split-bootstrap recognition); original startup defect `knw-1791815963552476308` has source/test repair but no serving closure.


### 2026-10-13T23:21:28.406231+00:00 — startup/storage repair qualification update

The earlier unit PASS/storage FAIL is preserved as historical evidence. Shared analyzer defects have now been repaired without modifying the Nooch query code or suppressing safety gates: checked Close initializers and the qualified split bootstrap are recognized. Source package regressions and storage-manager unit run `20261013-231238-5ce819c4` pass; the supported detector restart is healthy; live validation reports zero errors and two startup raw-handle warnings. Nooch storage run `20261013-231714-b3c867ad` passes. Remaining: acknowledge and qualify Nooch's repaired API build through the existing owner, then finish E30/connected/exact-build visual/restore acceptance. Product acceptance and native team continuation are not inferred from this repair.

Final adversarial tightening: return-before-reconciliation and pool rebinding regressions also pass; final storage-manager unit run `20261013-232826-4ca9559f` PASS, final deployed detector build `c878fd39…` healthy and live Nooch validation still has zero errors/two warnings. Summary: `docs/internal/delivery-operations/2026-10-12/sources/execution-evidence/2026-10-13/storage-repair-final-summary.json`.


### Instruction conflict — plan execution — 2026-12-01

The repository's `implementation-plan-execution` skill requires Plan Manager reads, execution logs, and boundary extensions. Nutrition Planner's active redesign plan §10 explicitly prohibits Plan Manager, and the operator's standing constraint repeats that prohibition. The more specific project authorization governs this work; no Plan Manager command was run. This is an unresolved skill/workflow conflict, not a product finding. Follow the active Nooch prohibition until its owner changes it.

### RESOLVED 2026-12-20 — Assisted URL recipe import fails on ordinary recipe pages

**Symptom:** Importing a recipe from a real page URL (for example `https://www.noracooks.com/chocolate-peppermint-cookies/`) failed first with `fetch_failed`, then, after the fetch succeeded, with `source_too_large`, so the assisted importer could not read the recipe.

**Root cause:** Two independent defects. (1) `providers.URLFetcher.Fetch` sent no explicit `User-Agent`, so Go's default `Go-http-client/1.1` was rejected with a 403 by common bot protection (Cloudflare) and surfaced as `fetch_failed`. (2) `assistance.MaxRecipeFetchBytes` capped the page at 512 KiB, below the ~557 KiB that real theme markup, styles, and scripts add around a few kilobytes of JSON-LD recipe data.

**Resolution:** The fetcher now sends a descriptive `User-Agent` and an `Accept` header covering the recipe media types, and the fetch ceiling matches the fetcher's own 2 MiB default while only the extracted recipe text (`MaxSourceBytes`, 24 KiB) is retained.

**Verification:** `TestURLFetcherSendsDescriptiveRequestHeaders`, `TestURLFetcherValidatesRedirectsAndResponseSize`, and the assistance import tests pass; the Nora Cooks page imports to a review proposal (name, 12 ingredients, 6 instructions) in the running scenario.

**Owner:** nutrition-planner.

**Refs:** `api/internal/providers/urlfetch.go`, `api/internal/assistance/import_parse.go`, `api/internal/assistance/import_service.go`, requirement `AI-003`.

### RESOLVED 2026-12-20 — A created recipe could be labeled draft yet never published

**Symptom:** A recipe created through `RecipeService.CreateRecipe` without `save_draft` came back as `revision=1 status=draft`. It could be edited and planned, but its status stayed `draft` forever because publishing (`publish_draft`) is rejected once the revision is no longer zero. `nutrition-planner recipe create` produced this state.

**Root cause:** `sqliteRepository.create` set `status=ready` only for curated sources and otherwise defaulted to `draft`, even though a non-draft create is a complete canonical revision (revision one).

**Resolution:** A non-draft create now records `status=ready`, matching curated installs and the publish flow that reserves `draft` for revision-zero drafts. The CLI command description no longer calls the result a draft.

**Verification:** `TestCanonicalCreateIsReady`, `TestUnpublishedDraftBecomesFirstCanonicalRevision`, and the recipe handler/CLI suites pass; the imported cookies recipe saves as `revision=1 status=ready`.

**Owner:** nutrition-planner.

**Refs:** `api/internal/recipe/sqlite.go`, `api/internal/recipe/recipe_test.go`, `cli/manifest.json`.

### RESOLVED 2026-12-20 — Meal fallback art drew a bowl for every food

**Symptom:** Every meal without an approved photo rendered as a top-down bowl of food. A cookie recipe (for example the imported Nora Cooks chocolate peppermint cookies) drew a bare brown-rice bowl, because none of its baking ingredients mapped to a drawable food. The fallback silently misrepresented the dish instead of honestly showing its shape.

**Root cause:** `renderPlate` had a single bowl-family renderer; `art.vessel` only swapped the rim, ceramic, and base. There was no notion of a dish *form*, and the ingredient vocabulary had no baking, dessert, handheld, or drink entries, so unrecognized ingredients fell through to an empty `brownrice` bowl.

**Resolution:** Split the generator into a data table, a drawing canvas, and a form registry. Seventeen dish forms now have their own composition (`bowl`, `plate`, `skillet`, `soup`, `cookie`, `bar`, `muffin`, `cake`, `toast`, `stack`, `wrap`, `sandwich`, `taco`, `pizza`, `salad`, `glass`, `mug`). `deriveForm` picks one deterministically from the recipe name, ingredients, meal signals, or an explicit `art.form`, so real meals need no extra data; unknown dishes still fall back to the bowl. Added baking/dessert/handheld/drink vocabulary and case- and whitespace-insensitive ingredient lookup for imported names. Each drawing self-describes its form through a `form-<key>` class, so the choice is queryable.

**Verification:** `plate.test.ts` covers determinism and clean rendering of every form in every state, the name/ingredient inference table, food-vocabulary integrity, and the real cookie recipe (renders `form-cookie` with chocolate dough and candy flecks, never `form-bowl`). The full UI suite (918 tests), type-check, lint, and production build pass; the live Meals page shows the new varied forms.

**Owner:** nutrition-planner.

**Refs:** `ui/src/nooch/plate.ts`, `ui/src/nooch/plateForms.ts`, `ui/src/nooch/plateCanvas.ts`, `ui/src/nooch/plateData.ts`, `ui/src/nooch/plate.test.ts`.

### RESOLVED 2026-12-20 — Recipe detail fallback drew the dish without its ingredients

**Symptom:** The same recipe looked complete in the Meals list but lost most of its detail on the recipe detail page. The imported chocolate peppermint cookie appeared as a plain golden cookie with no chocolate, chips, or candy cane in the detail hero.

**Root cause:** `MealMediaFrame`'s built-in fallback passed only `seed` and `name` to the drawn `Plate`; the ingredient list was dropped. The Meals card happened to pass its own `fallbackContent` with `ingredients`, so the bug was invisible there. Without ingredients, the form still inferred "cookie" from the name, but the dough colour and every topping come from the ingredients, so the drawing fell back to a generic plain cookie.

**Resolution:** `MealMediaFrame` now accepts an optional `ingredients` prop and feeds it to its drawn fallback. The recipe detail page passes the pinned revision's ingredients, and the Explore card and starter review pass theirs; the default fallback is now honest on every surface, not only where a caller happened to override it.

**Verification:** New `mealMedia` test renders the frame with the cookie's ingredients and asserts the `form-cookie` class and the candy-cane colour. Live check of the detail page (Reading view) confirms `plate st-full form-cookie` with dark dough, chips, and candy. The full UI suite passed 919 tests; type-check, lint, and the production build pass.

**Owner:** nutrition-planner.

**Refs:** `ui/src/features/media/mealMedia.tsx`, `ui/src/features/recipe/RecipeDetailPage.tsx`, `ui/src/features/explore/ExplorePage.tsx`, `ui/src/features/explore/StarterRecipeReview.tsx`, `ui/src/features/media/mealMedia.test.tsx`.

### RESOLVED 2026-12-20 — Savoury cakes drew as dessert layer cakes

**Symptom:** "Spinach lentil potato cakes" and "Rice cakes" rendered as a frosted dessert cake slice on the Meals page.

**Root cause:** The form-inference name rule `/\b(cakes?|cheesecakes?|g[âa]teaus?)\b/` matched any name containing "cake", including savoury patties like potato, fish, rice, or bean cakes.

**Resolution:** A rule now runs before the cake rule that maps savoury cake names (`potato`, `fish`, `crab`, `rice`, `corn`, `oat`, `bean`, `lentil`, `chickpea`, `quinoa`, `veggie`, `vegetable`, `zucchini`, `cod`, `salmon`, `tuna` + "cake(s)") to the `plate` form. Real dessert cakes and cheesecakes are unaffected.

**Verification:** Two `deriveForm` cases added to `plate.test.ts` (`Spinach lentil potato cakes`, `Rice cakes` → `plate`). Full UI suite passed 921 tests; type-check, lint, and the production build pass.

**Owner:** nutrition-planner.

**Refs:** `ui/src/nooch/plateForms.ts`, `ui/src/nooch/plate.test.ts`.

### RESOLVED 2026-12-20 — Object dish forms read as flat clip-art

**Symptom:** Only the bowl and cookie forms read as food. The cake stood on its pointy end, the taco was a brown box, the burrito had the wrong silhouette and a face-like open end, and the brownie, muffin, toast, and pancakes were flat shapes. The operator rejected them as "really bad".

**Root cause:** The object forms were drawn as flat front-on shapes with little volume, so they read as symbols of the dish rather than the dish.

**Resolution:** Every object form was rebuilt in a consistent 3/4 view against a real reference: the cake as a wedge with visible sponge/jam layers, a frosted top and rim, and a cherry; the brownie as a chunky block with a crackled glossy top; the muffin as a fluted liner with a domed, cracked top; toast as a crust edge with real thickness and a spread blob; pancakes as four stacked discs with pooled syrup; the burrito as a tilted roll with fold seams, grill char, and a filled open end; the taco as a U-shell with a shadowed interior, a filling mound, and a rim highlight; and the pizza with a wavy crust and melted cheese.

**Verification:** Rendered galleries of every form and state were reviewed (`/tmp/opencode/plate-v7.png`, `/tmp/opencode/object-v3.png`); the live Meals page was confirmed to serve the new art across every form. Full UI suite passed 921 tests; type-check, lint, and the production build pass.

**Owner:** nutrition-planner.

**Refs:** `ui/src/nooch/plateForms.ts`, `ui/src/nooch/plateCanvas.ts`.
