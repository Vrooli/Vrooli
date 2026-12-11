---
name: "unit-health-improve"
description: "Regulate Unit Health, the unit-test instrument, against its setpoint: self-maturity by repair, calibration and corpus floors, mutation signal, holdout agreement before any rule leaves advisory, unknown share, declared-versus-emitted codes, reviewed evidence, traceability, fleet adoption, and external friction. Routes each out-of-band row to a repair inside unit-health, a corpus move, or an owner."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["unit-health", "improve", "self-improvement", "control-loop", "setpoint", "calibration", "holdout", "test-quality"]
  icon: "gauge"
  status: "active"
  revision: 4
  createdAt: "2026-09-04T00:00:00Z"
  updatedAt: "2026-11-20T00:00:00Z"
  requires:
    scenarios: ["unit-health", "program-runtime", "test-genie", "agent-manager", "vrooli-memory"]
    commands: ["unit-health validate scenario", "program-runtime library run", "vrooli-memory journal note", "prompt-manager skill read"]
    skills: ["unit-health", "improvement-do-and-dont", "scenario-work-ladder", "test", "architecture-lenses"]
  origin:
    kind: "authored"
---
## Practice focus: Unit Health Improve

Regulate Unit Health against the setpoint below. The plant is the instrument itself: the maturity contract, the seven-rule test-quality catalog and its adapters, the calibration corpus and holdout discipline, the sampled-review program, and the trust the Test Genie `unit` phase places in all of it. An agent whose task is Unit Health (`goal-loop` or a `scenario-improvement-campaign` mandate) reads this skill. It never edits another scenario's tests, manifests or programs; it files.

Required reading: `prompt-manager skill read unit-health` (the usage skill), `improvement-do-and-dont` (anti-gaming, cited in §6), `scenario-work-ladder` (where code routes go), `path:docs/reference/test-quality-rules.md` (catalog, support profiles, promotion prerequisites), `path:docs/reference/maturity.md` (capability ladders, declared-but-not-emitted codes) and `path:docs/internal/PROBLEMS.md` (the ledger; §5 reads it every cycle).

### 1. Focus and scope

Every rule Unit Health emits is calibrated against independent evidence, honest about what it cannot observe, cheap enough to run on every applicable target, and adopted by the phase that gates on it. Unit Health reaches its own top rung by repair, never by relaxing what it measures. In scope: the setpoint rows, repair of unit-health's own tests, adapters, analyzers, catalog, corpus and docs, corpus curation moves the owner exposes, filing ladder rungs against unit-health, and `vrooli-memory remember` for owners of sensors this board reads elsewhere. Out of scope: editing another scenario's tests or policy profile to move a row (file instead); lowering a coverage floor, widening a waiver or changing a rule's enforcement without a recorded owner decision; the usage skill's content; Test Genie's phase policy.

### 2. Setpoint

Bands are targets. Current readings are generated into `path:docs/reference/setpoint-readings.md`: re-read them every cycle with `program-runtime library run unit-health.setpoint-read --provenance operator --json` and write them with `python3 scenarios/unit-health/scripts/regenerate-setpoint-readings.py <envelope>`. A stale date is unknown; a row marked `unavailable` stays unknown and is routed by its exact reason in §5.

| Row | Sensor | Band |
|---|---|---|
| self-maturity | `unit-health validate scenario unit-health` → `assessment.local` level, next level, blocking codes, per-capability levels | every capability at its top rung; no blocking codes |
| self-execution | `unit-health validate scenario unit-health --execution` → `evidence_stages.executed`, `LOW_COVERAGE` count | executed=passed; 0 `LOW_COVERAGE` |
| unknown-share | `test_quality.results` grouped by rule: unknown ÷ assessed, excluding `not_applicable` and `NOT_EXECUTED` | worst rule ≤ 0.05; every unknown reason in the closed vocabulary |
| rules-promoted | `test_quality.results[].enforcement` per rule | undecided: a rule leaves advisory only by §5's route with a dated owner decision; `target` stays null |
| reviewed-evidence | `evidence_stages.reviewed` | supplied |
| requirement-traceability | `traceability.unavailable_reason` and `requirement-link` violations | owner reachable; 0 untagged |
| calibration-floor | `unit-health calibrate run --partition inventory` → matched ÷ implemented development cases, recorded floor | matched = implemented; floor in `development.json` |
| corpus-implemented-share | `unit-health calibrate corpus` → implemented, retired, and specified cases | implemented + retired = specified |
| holdout-agreement | `unit-health calibrate run --partition reviewed-holdout --holdout <id> --rule <rule>` → false positives, false negatives, unknowns per rule | FP rate within the rule's declared budget on a reviewed holdout of at least `num[threshold]:30` cases |
| declared-vs-emitted | maturity spec finding codes minus codes with an analyzer emitter | 0 |
| mutation-signal | `unit-health.mutation-pilot` through `unit-health/mutation/pilot` → killed ÷ valid mutants | kill rate ≥ 0.95; derived from comparable runs, never lowered by a later read |
| fleet-adoption | bounded roster via `unit-health/validate/scenario` plus `lib.test_genie.validation_digest(caller_scenario=<target>, limit=20)` → applicable, covered, uncovered, child failures | uncovered = 0; child failures explicit |
| external-friction | `lib.agent_manager.friction_digest(scenario="unit-health", window_days=7)` → recurring count and top fingerprints | no recurring fingerprints on unit-health commands |

Every row but declared-vs-emitted reads in the program; self-execution and mutation-signal need `execution=true`. Fleet applicability uses the explicit bounded `roster` input until the registry-sweep binding exists.

### 3. Sensors

Read every row through `run unit-health.setpoint-read` (contract `.vrooli/program-runtime/setpoint-read.json`; inputs `target`, `execution`), which makes one validation read, one inventory calibration read, one holdout read and the bounded fleet child reads. Validity: self-execution needs `execution=true` (the default read declines with `kernel_invoke_budget`; a changed coverage floor is a new baseline); unknown-share excludes `NOT_EXECUTED` results from the denominator and counts them separately, never as clean; requirement-traceability with any `unavailable_reason` but `NONE` is `unreliable:<reason>` with `in_band` null.

- **calibration-floor, corpus-implemented-share, holdout-agreement:** `unit-health/calibrate/run` returns the bounded inventory, development floor and case outcomes; unknown and mismatched cases stay visible and no expectation counts as an observation.
- **declared-vs-emitted:** `pending_telemetry`; hand-read the `maturity.findings` codes in `.vrooli/test-genie.json` minus the codes emitted under `api/internal/validation/`.
- **mutation-signal:** `execution=true`, `mutation_package=./internal/testquality/...`, `mutation_seed=pilot-1`, `mutation_floor=0.95` (two comparable pilots each killed `num[sot]:20` of `num[sot]:20` valid mutants). A failed pilot is unreliable, not zero.
- **fleet-adoption and external-friction:** a scenario with a workspace is applicable; coverage needs child status `ok` with a terminal receipt and evidence; child failures are listed separately, never counted as covered, uncovered or zero (`unreliable:<class>`).

A Test Genie receipt of an executed unit phase outranks this scenario's plan-only read of the same target.

### 4. Golden corpora

- **Development cases:** `api/internal/testquality/testdata/development.json` (`num[sot]:42` of the `num[sot]:81` cases in `case-specification.json`); floor matched = implemented, `num[sot]:42/42@2026-09-09`.
- **Native Vitest conformance:** `api/internal/testquality/testdata/native/vitest-v2/` via `run-native.mjs` against `native-expected.json`; Vitest 2.1.9 only (another version is a new profile, not a floor change).
- **Reviewed holdout:** `api/internal/testquality/testdata/holdouts/assertion-observation-go-v1/` (`num[sot]:30` Go tests); `assertion-observation` FP budget 0.05, current `num[sot]:30/30` observed, `num[sot]:0` unknown; labels precede observations, the single-reviewer limitation stays explicit, catalog decision `requested`.

A run below floor is a stop: no other route runs until the corpus route is taken and the re-read matches. This skill never lowers a floor or relabels a development fixture as a holdout (the harness rejects mixed partitions).

### 5. Routes

The board rows and the problems ledger (`docs/internal/PROBLEMS.md`) both feed this section; a ledger entry has no target or sensor, so it is routed from here. Repair rows are in-cycle changes inside unit-health under the active mandate, Curation rows are corpus or catalog moves the owner exposes, Filing rows hand off.

| Kind | Row out of band | Route |
|---|---|---|
| Repair | self-maturity below top rung | Read the blocking code's `evidence`. `TEST_UTIL_MISSING` on cli: add the shared root only with a consumer test using it. `MISSING_INJECTABLE_SEAM` on api: add the clock, env or logger seam where a test needs it (`architecture-lenses`). Never edit `.vrooli/testing.json` to clear a row |
| Repair | self-execution `LOW_COVERAGE` above 0 | Test the reachable paths in the named files; a `cmd/` binary at 0% is covered through the package it calls, not a smoke test importing main |
| Repair | unknown-share above 0.05 | Read the unknown reasons. `EXTERNAL_HELPER_UNRESOLVED`: extend the adapter's helper resolution with a calibration case first. A reason outside the closed vocabulary is a W2 evidence defect |
| Repair, then decision | rules-promoted, holdout passed | Record the owner decision (date, rule, budget, holdout id) in the catalog entry, then change `defaultEnforcement`; never the reverse |
| Repair | reviewed-evidence not supplied | Fix the sampling program's input first (ledger 2026-09-09: metadata only); triage labels are not review |
| Filing, then Repair | requirement-traceability owner unavailable | `vrooli-memory remember` for the requirements owner with the `unavailable_reason`; separately W2 here: link the `num[sot]:24` `planned` requirements to their tests or mark them unvalidated |
| Curation | calibration-floor below floor | Only this route runs. Read the mismatched case's forbidden observations; fix the adapter or (new `rationale`) the case; record which |
| Repair | corpus-implemented-share below `num[sot]:81/81` | Implement the next family in specification order (adapter first, fixture second), or record a retirement reason when the evidence kind is outside static calibration |
| Repair | holdout-agreement pending | Re-read the holdout through `unit-health calibrate run` and the setpoint program; enforcement stays advisory until the dated catalog decision is `approved` |
| Repair | declared-vs-emitted above 0 | Per code, implement its emitter from the typed catalog or remove it from the spec, PRD target and `maturity.md` in one change |
| Repair | mutation-signal below 0.95 | Re-run the pilot on the recorded package with `execution=true`, inspect surviving valid mutants, strengthen the owning tests; never lower the floor or count invalid, equivalent, out-of-contract, infrastructure-failure or unknown receipts as killed |
| Filing | fleet-adoption uncovered or child failure | Record the target owner, digest state, and receipt ID with `vrooli-memory remember`; a child failure is never silently no coverage |
| Filing | external-friction recurring fingerprint | A unit-health command defect is W3 here; skill prose goes to `skill-validation` |
| Filing | Test Genie dependency undeclared | `vrooli-memory remember` for test-genie: declare validation providers under `dependencies.scenarios` |

Take the smallest intervention that advances an approved outcome without breaching a floor.

### 6. Anti-gaming

`improvement-do-and-dont` §1 (D1-D3) and §2 (the skeptic test) apply verbatim. Each of these is zero credit and a review flag: lowering a coverage floor, adding a waiver or changing a policy class in `.vrooli/testing.json` to clear self-maturity or self-execution (`UNIT_POLICY_WEAKENED` and `UNIT_POLICY_WAIVER_INVALID` catch this elsewhere; the owner is bound too); shrinking a denominator (excluding files from coverage include, skipping directories in discovery, emitting fewer rule results); reclassifying `unknown` as `checked_clean` or extending the closed reason vocabulary to hide a missing cause; relabelling development fixtures as holdout, or writing holdout labels after seeing observations; deleting or loosening a failing corpus case, widening a forbidden-observation list to admit current output, or re-deriving a floor from non-comparable runs; deleting a dead finding code without the PRD and reference doc; changing `defaultEnforcement` without a dated owner decision or counting metadata-only model labels as reviewed evidence; reading zero violations on unit-health itself as adequacy; citing an `execution=true` read taken only where it passes as fleet evidence.

### 7. Evidence and stop rules

One `vrooli-memory journal note --kind work-record` per cycle: `--trigger "<goal> cycle <n>: <row> <reading> vs <band>"`, `--approach "<route row text>"`, `--evidence "<before> -> <after> on <sensor>"`, `--outcome "<in band | filed <ref> | reverted | unavailable: <reason>>"`. A sensor unavailable for `num[threshold]:three` cycles becomes a `docs/internal/PROBLEMS.md` entry with dated readings (and W2); filings against other owners use `vrooli-memory remember` with the board row as the observation. Keep no parallel ledger: the readings file and the work record are the evidence.

Stop when: calibration-floor is below floor (only the corpus route runs); a route would change a floor, waiver, forbidden-observation list, policy class or a rule's enforcement (the owner's recorded decision comes first); the mutation pilot or a calibration run would touch the shared worktree (disposable workspace or nothing); a route needs a grant the session lacks (`refused_no_grant`); the session's inference or delegation ceiling is reached (journal; open no new session); a row reads `unavailable` with a transient reason (journal, never estimate). Every readable row in band for `num[threshold]:two` consecutive cycles with every pending row owned by a filing: propose close-out to the operator and stop.

### 8. Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `unreliable:validate-read-failed` or `scenario_unreachable` on every row | unit-health API stopped or stale CLI port: `vrooli scenario status unit-health`, start through the lifecycle, re-read, never estimate |
| unknown-share 1.0 for Vitest rules, or self-execution never reads | Plan-only results are `NOT_EXECUTED` and the default read declines with `kernel_invoke_budget`: pass `execution=true` (or `--execution` from the shell) |
| The regeneration script rejects the envelope | The skill table and `signals.rows` disagree on a row name: change both together |
| `TEST_UTIL_MISSING` fires while the projection check passes | The readers resolve the root differently (ledger 2026-09-09): repair the reader, add a calibration case, then the workspace if a consumer needs the root |
