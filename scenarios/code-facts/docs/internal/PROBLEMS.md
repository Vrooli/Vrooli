# Problems

## Remaining Contract-Only Evidence

Target resolution, surface inventory, parse-unit discovery, analyzer brokering, generic fact normalization, cache persistence, proto adoption proof, and REST endpoint proof are implemented. `cli_proofs` and `ui_widget_proofs` still return typed `unsupported` evidence until later phases.

Future consumers should treat these families as explicit non-goals for the current Code Facts launch. `test-genie`, `cli-health`, `ui-health`, and `swarm-manager` can adopt the existing target/surface/import/reference/call/proto/endpoint facts now, but command-level and widget-level proof semantics still need their own product requirements and fixtures.

## Full Scaffold Health

Initial `make test` failed on generated scaffold drift: missing REST `proto_payloads`, React Router future warnings, duplicate navigation landmarks, Go formatting, and malformed template measure metadata. Phase 5 and Phase 6 removed those blockers for the active Code Facts surfaces.

## Provider Availability

Code Facts does not require live graph services in unit tests. Its Go provider now calls API Core `gograph` directly, with source tests for extraction and workspace-unsupported classification; it no longer depends on a running Go Code Graph service. TypeScript and JavaScript still use the TypeScript Code Graph service, so live integration coverage for that provider remains open. Provider failures continue to map to typed `unknown` or `unsupported` evidence unless strict mode is requested.

Phase 13 manually validated the live provider path against `proto-health` with `code-facts facts describe scenario:proto-health --include all --no-cache --json`. The TypeScript provider currently returns typed `typescript-code-graph.type_check_failure` warnings with `[object Object]` messages for many generated UI files; Code Facts preserves those as `unknown` warnings and `proto-health` filters noisy non-proof diagnostics. A future TypeScript Code Graph hardening pass should make those diagnostics human-readable.

## Proof Synthesis Limits

Endpoint proof synthesis is deliberately static and conservative. Endpoint route proof becomes `proven` only when graph facts expose route path/method attributes supported by a Code Facts framework adapter; otherwise Code Facts reports `unknown` or `missing` rather than inferring success from endpoint metadata alone.

As of 2026-06-13, `go-code-graph` emits `go_route_registration` facts for supported static Go route registrations, and `typescript-code-graph` emits generic Express route-registration facts for literal Express `app.METHOD` and `router.METHOD` calls. Code Facts maps both into `FACT_FAMILY_CALLS` and proves endpoints through the `go.http` and `ts.express` adapters. Remaining route-proof unknowns should now mean either the provider was unavailable, the route shape is dynamic/unsupported, no adapter supports the framework, or the endpoint declaration does not match static route evidence.

Express payload proof is intentionally partial. Import-only evidence is `unknown`, wrong generated payload usage is `contradicted`, and missing handler-local payload usage is `missing` for supported static routes.

## Deferred Consumer Adoption

Phase 13 intentionally did not migrate additional consumers. Follow-up candidates:

- `architecture-cartographer`: reuse Code Facts target discovery and provider brokering rather than duplicating graph-provider routing.
- `test-genie`: use Code Facts for declared endpoint, CLI, and UI implementation evidence once command/widget proof families are designed.
- `cli-health` and `ui-health`: consume Code Facts for discoverability and generated-client usage proof.
- `swarm-manager`: consume Code Facts surface and capability inventory for higher-level ecosystem planning.

## Work ladder

- Rung: W3
- Evidence: The public Search handler now serves active generation `phase11-compact-v5` exclusively through the persistent SQLite catalog and FTS index. A source-free regression proves queries continue after the source tree is removed. The generation contains 53,409 classified files and 231,719 search documents in 1,588,555,776 bytes; build RSS high-water was 99.97 MiB. Exact and hybrid current/three-times performance gates pass. Both registered Search Hub suites passed 15/15 reviewed cases, and federation status reports both leaves reachable, ready, fresh, and on the active generation.
- Freshness evidence: ordinary file changes are polled every five seconds, deduplicated against catalog size/modification metadata and then content hash, and atomically replace catalog plus FTS rows. The regression measurement completes below the 15-second budget and proves cache invalidation, stale suppression, and deletion. A five-minute revision-delta and path-inventory audit repairs clean committed changes, untracked deletions, and dirty-path reverts without re-reading the complete corpus; a missing checkpoint retains a full correctness fallback. Policy/model/schema changes retain isolated shadow promotion and rollback.
- Measured: 2026-08-21

### 2026-12-11 — Watcher refresh repeats whole-repository Git status

- Rung: W3 (implementation performance defect; existing freshness contract retained).
- Evidence: The Linux watcher already identified relevant paths, but every wake-up discarded them and ran `git status --untracked-files=all` over all governed roots. The host showed sustained Code Facts CPU and extreme cumulative file-read/syscall counts while the shared source tree had heavy write churn.
- Change: Preserve and deduplicate inotify paths, reconcile file-level events directly, and retain the bounded dirty-path batch queue in memory. Full Git scans are reserved for startup, directory changes, overflow, and portable metadata events; batch continuation no longer repeats Git discovery.
- Gate: Formatting and diff checks only; no tests, build, or live restart were run. Keep W3 verification open until the existing freshness and recovery evidence is re-exercised.

## 2026-09-15 — 3.9 GB heap and unhealthy for 32 days on minimouse

- Rung: W3 (runtime environment defect, not a code-facts contract gap)
- Evidence: On minimouse, code-facts-api (pid 80100) had run for 32 days with `/health` 503 `unable to open database file (14)`, a 3,930 MB Go heap and a 4,292 MB footprint on an 8 GB host. Its cwd was `~/.vrooli.bridge-old-18984/...`: a Bridge working-tree ship had swapped `~/vrooli` for a new snapshot and deleted the old tree. That also deleted `scenarios/code-facts/data/code-facts.db`, and nothing restarted the process. After a lifecycle restart the footprint is 29 MB and health is 200. Locally the same build holds 260 MB RSS after 30 hours with a full index.
- Cause of the heap growth: not isolated. The orphaned process exposed no profile, and it was restarted to restore service. The growth happened only while every database operation failed. A fresh process does not reproduce it.
- Owner of the real fix: vrooli-bridge working-tree ship. Gitignored in-tree data must survive a ship, and stale processes must be restarted.
- Also fixed here: the duplicate local request logger was removed. api-core's access log is the single request log and no longer logs repeated `/health` probes.
- Measured: 2026-09-15
