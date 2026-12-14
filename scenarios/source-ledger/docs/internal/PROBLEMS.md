# Problems — Source Ledger

Persistent register of known issues, tech debt, and deferred work
specific to **this** scenario. Future agents read this file to avoid
re-discovering the same constraint.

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

## Current Working Rung

**W3 — moved engine gate.** Phases 12–14 established and validated the
scenario contract, generated service boundary, migration ownership, degraded
mode, latency ceilings, and the behavior-preserving source-ledger engine move.
The next rung is corpus migration; keep the `vrooli-memory` implementation
intact until cutover proves the new authority path.

### 2026-08-07 — Phase 14 residual advisories

**Symptom:** The passing source-ledger suite still reports architecture and
proto-health advisories: moved domain packages use the existing `*sql.DB`
repository seam, capabilities is a REST probe without a local proto domain,
and code-facts proof is unavailable because the repository contract advertises
an unsupported `project` target kind.

**Root cause:** Phase 14 is intentionally a pure move. Converting every
repository to the routed seam or changing the operational probe contract would
change the move's behavior and scope; the code-facts issue is infrastructure
owned.

**Workaround:** Source-ledger storage validation passes, routed lifecycle tests
pass, and both scenario suites pass 20/20. Track routed-repository conversion
and capabilities contract cleanup as explicit follow-up work rather than
silencing the analyzers.

**Real fix:** Complete the routed-repository conversion and either add a typed
capabilities contract or classify the REST probe as a supported shared
operational surface.

**Owner:** Source Ledger extraction / API-core contract owners.

**Refs:** `api/internal/{facets,forest,journal,policy,recall}`,
`api/handlers/capabilities`, proto-health, storage-manager, Phase 14 evidence.

### 2026-08-07 — Runtime surface language advisory

**Symptom:** Scenario Dependency Analyzer reports one advisory finding for
`scenarios/source-ledger/runtime` because the generated runtime surface has no
supported language evidence yet.

**Root cause:** The scaffold's runtime directory is not an implementation
surface in this contract phase; the Go API and CLI are the authoritative
surfaces until the service boundary is built.

**Workaround:** Treat the finding as advisory while API, CLI, and lifecycle
health checks remain green. Do not add a placeholder runtime implementation to
silence the inventory.

**Real fix:** Add the actual runtime surface or an explicit supported Code
Facts classification when the service contract is implemented.

**Owner:** Source Ledger extraction work.

**Refs:** `docs/concepts/ARCHITECTURE.md`, Scenario Dependency Analyzer health
output, Phase 13 service-contract work.

### 2026-08-07 — Orientation scaffold-health freshness race

**Symptom:** `template-manager guidance next source-ledger` invokes the
declared `make test` scaffold check, but that nested run can terminate before
phases with `source tree changed after admission`; the direct comprehensive
suite remains green.

**Root cause:** The orientation command check and Test Genie admission/freshness
boundary are not coordinated for a server-owned run that creates durable test
evidence during its own lifecycle.

**Workaround:** Use the direct server-owned `vrooli scenario test source-ledger
--preset comprehensive` command and wait on its printed run handle. The latest
direct run `20260807-230918-45c5fccb` passed all 20 phases.

**Real fix:** Make the orientation scaffold check consume a completed,
server-owned run or make Test Genie admission ignore only run-owned artifacts
without weakening source freshness for real source edits.

**Owner:** Template-manager / Test Genie infrastructure.

**Refs:** `scenarios/test-genie/api/internal/orchestrator/suite_execution.go`,
`packages/freshness-go/treedigest`, Phase 12 orientation gate.

### 2026-10-28 — Business evidence not current after scope-faceted federation correction

`business-health validate scenario source-ledger --json` returned FAILED: no requirements-sync snapshot was available and SL-P0-003, SL-P1-001, SL-P1-003, SL-P1-006 and SL-P1-007 have complete-status claims not earned by current snapshot/manual attestation. The scoped federation correction preserves the P0 isolation goal and changes P1 discovery to one scope-faceted provider; the W1 gate is not certified. Unit Test Genie run `20261028-190034-f97b1a09` passed, and live scope controls passed; those do not prove the unrelated claims. Reconcile statuses and obtain appropriately scoped evidence under the business-health owner rather than manufacturing attestations or treating unit success as full certification.

### 2026-11-04 — Federated scope reads exceed Search Hub's provider budget

**Symptom:** Search Hub's 7-day metrics show the `source-ledger.scopes` provider degraded on 1,941 of 2,204 routed calls (88.1%), with 1,142 timeout reasons and provider p95 latency of 4,007 ms. Source Ledger itself reported healthy. One end-to-end `vrooli-memory recall` invocation took 5.134 seconds, while a historical fixed-query-embedding benchmark measured 1.638 seconds p95 for the SQL/vector path at a 22,509-node corpus. These measurements use different call paths and do not isolate one latency source.

**Root cause:** The evidence points to a call-path budget mismatch: Search Hub drops a provider leg around four seconds, while Source Ledger's query embedding request allows up to 15 seconds. The previous recall CTE also computed the latest facet assignment across assignments before narrowing to entries in the requested scope. Query embedding latency and SQL latency were not captured separately, so their individual contributions remain unknown.

**Workaround:** Treat a timed-out provider as missing evidence, never as a zero-result answer. Continue with an authorized, equivalent source or proceed with the task while recording the unavailable corpus and the affected query. Do not widen global Search Hub timeouts to hide one provider's latency.

**Real fix:** The latest-assignment queries now apply the requested scope inside the CTE; supporting assignment, mark, and scoped-time indexes are active after a healthy lifecycle restart. Remaining work: measure embedding, SQL candidate loading, vector scoring, and serialization separately against the current corpus, then compare warm/cold recall p95 against Search Hub's provider budget and adjust the owner boundary only from measured evidence.

**Owner:** Source Ledger for query path and indexes; Search Hub for federation budget policy.

**Refs:** `api/internal/recall/sqlite_source.go`, `api/internal/{facets,journal,forest}/schema.sql`, `docs/internal/PERFORMANCE.md`, Search Hub provider-quality-read evidence from 2026-11-04.

### 2026-12-13 — Supersession mark endpoint contract is incomplete

**Symptom:** `MarkSuperseded` can return success without inserting a mark when the source entry is absent from the requested scope, and it can store a replacement ID that does not identify an entry in that same scope. Callers cannot distinguish a recorded mark from a no-op.

**Root cause:** The repository inserts through `INSERT ... SELECT WHERE EXISTS` but ignores the affected-row count and never validates the replacement endpoint. The approved PRD and decision log do not define missing-entry, cross-scope replacement, or repeated-mark semantics, so the correct error and retry behavior remain undecided.

**Workaround:** Treat a nil response as unverified until the behavior is specified; do not use this operation as a cross-source case relation.

**Real fix:** Record the owner-approved endpoint and retry contract, then implement it with focused tests. Preserve scope isolation and append-only source history.

**Owner:** Source Ledger.

**Refs:** `api/internal/facets/sqlite.go:335`, `api/internal/facets/service_test.go:213`, `api/internal/recall/sqlite_source_test.go:360`, `packages/proto/schemas/source-ledger/v1/facets/facets.proto:105`, `docs/internal/DECISIONS.md`, `PRD.md`.

## Architecture Drift

Use this section for deferred findings from `architecture-lenses`.
Do not create a standalone architecture-audit report unless the work is
a migration handoff with a planned retirement path back into
`ARCHITECTURE.md`, `SEAMS.md`, or this file.

| Area | Drift | Maturity Impact | Real Fix |
|---|---|---|---|
| No known architecture drift beyond the advisory recorded above. | The runtime directory remains a future implementation surface. | Advisory only. | Implement the Phase 13 service boundary and classify or replace the runtime surface. |

## Cross-references

- [`PROGRESS.md`](PROGRESS.md) — lifecycle log (forward-looking)
- [`SEAMS.md`](SEAMS.md) — boundary registry (load-bearing for tests)
- [`TESTING.md`](TESTING.md) — test patterns
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — generic-template issues
