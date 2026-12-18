---
name: "tidiness"
description: "Maintainability cleanup, long-file and complexity debt, issue queues, and cleanup campaigns"
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["steer","tidiness","audits"]
  tags: ["skill","audit-technique","maintainability"]
  icon: "list-checks"
  status: "active"
  targetDimensions: ["tidiness"]
  targetToolId: "run-agent"
  programmaticHome: "test-genie:tidiness"
  revision: 4
  createdAt: "2026-06-15T00:00:00Z"
  updatedAt: "2026-11-12T07:09:45Z"
  requires:
    scenarios: ["prompt-manager", "test-genie"]
    commands: ["prompt-manager", "prompt-manager skill", "prompt-manager skill read", "test-genie execute"]
  origin:
    kind: "authored"
---

## Steer focus: Tidiness

Prioritize **making `scenarios/{{TARGET}}/` easier to maintain by reducing file/function bloat, duplication, technical-debt markers, stale cleanup queues, and campaign drift**. Use Tidiness Manager for maintainability findings; leave lint, type-safety, and strict config policy to Quality Health.

Required reading:
- `prompt-manager skill read scenario-work-ladder improvement-do-and-dont`
- `scenarios/tidiness-manager/README.md` - active Tidiness Manager scope and CLI entrypoints.
- `scenarios/tidiness-manager/PRD.md` - maintainability and campaign goals.

Read first when present:
- `scenarios/{{TARGET}}/docs/internal/PROBLEMS.md`
- `scenarios/{{TARGET}}/docs/internal/PROGRESS.md`
- `scenarios/{{TARGET}}/docs/internal/SEAMS.md`
- `scenarios/{{TARGET}}/docs/concepts/ARCHITECTURE.md`

---

### 0. Programmatic Validation - run this first

Start with the maintainability scan:

```bash
tidiness-manager scan {{TARGET}} --type tidiness
```

Use JSON when you need stable evidence for a handoff or tool consumer:

```bash
tidiness-manager scan {{TARGET}} --type tidiness --json
tidiness-manager score {{TARGET}} --json
tidiness-manager issues list --scenario {{TARGET}} --json
test-genie execute {{TARGET}} --phases tidiness --json
```

Select reduction candidates from current shared graph and policy evidence. Choose the goal from the debt you intend to remove, then choose its evidence owner:

| Goal | Analysis | Evidence owner |
|---|---|---|
| `reduce-duplication`, `reduce-complexity`, or `reduce-dead-code` | `structural` | Code Facts graph and Tidiness detectors |
| `policy-compliance` | `policy` | Scenario Auditor findings |
| Mixed or exploratory scope | `all` | Both owners, with each result retaining its owner |

Use an explicit pair for a real repair. Use `all/all` only to discover which goal fits; rerun with a specific pair before selecting work.

```bash
tidiness-manager recommend-refactors {{TARGET}} --goal reduce-dead-code --analysis structural --limit 10
# Or for an obligation/policy issue:
tidiness-manager recommend-refactors {{TARGET}} --goal policy-compliance --analysis policy --limit 10
```

Read the response's `source_hash`, `config_hash`, provider status, warnings, architecture, prerequisites, safe order, first action and validation guidance before editing. A warning means the matching evidence is incomplete; it makes an empty result inconclusive. Do not infer findings from an unconsulted provider. Structural rows rank measured expected net lines only when exact calibration is available. Apply a precision/recall frame only when its source and detector config match. Do not generalize target rates to other scenarios or the fleet. Keep missing precision and recall unknown; synthetic regressions are not historical measurements. Scenario Auditor findings retain their detector identity and are not reduction estimates. Verify callers, owner tests and the measured whole-boundary delta before recording a successful approach.

Tidiness Manager gets source-file inventory and non-empty line counts from
Code Facts `FILE_METRICS`, backed by its active catalog. A stale or unsupported
catalog warning means the counts are not complete; reconcile Code Facts and
rerun the scan before using file-size findings. TODO/FIXME/HACK and comment
metrics remain language-specific analysis results and carry their own support
limits.

---

### 1. Scope Boundaries

**In scope:**
- long files and oversized functions
- complexity hotspots, coupling, duplication, and repeated logic
- TODO/FIXME/HACK debt that blocks maintainability
- issue queue hygiene: list, resolve, ignore with notes, reopen
- cleanup campaigns, expected-net reduction ranking and visit coverage
- durable scenario docs for deferred cleanup debt

**Out of scope:**
- lint/type/static-quality contracts, strict config comments, and suppressions; hand off to `quality-health`
- architecture-level domain relocation and import-cycle design; hand off to `architecture-lenses`
- test coverage or assertion quality; hand off to `test`
- visual polish or copy refinement unless it removes actual maintenance risk; hand off to `polish`
- large feature work that only happens to touch messy files; hand off to the relevant feature or scenario-maturity skill

---

### 2. Tidiness Maturity Model

Assess maturity by observable scan/campaign artifacts.

| Level | Name | What exists | When to stop here |
|---|---|---|---|
| 0 | No tidiness scan | `tidiness-manager scan {{TARGET}} --type tidiness` cannot run or has no meaningful target. | Stop only to restore scan availability. |
| 1 | Basic inventory | The scan reports file-size and technical-debt marker findings for the scenario. | Stop when obvious file/TODO inventory exists. |
| 2 | Metrics surfaced | Complexity, duplication, coupling, and score breakdowns are available through scan/score output. | Stop when hotspots are visible but not yet organized into work. |
| 3 | Issue queue usable | `tidiness-manager issues list --scenario {{TARGET}}` shows normalized issues with severity, category, file, and remediation. | Stop when agents can pick and close focused cleanup items. |
| 4 | Campaign workflow active | Campaigns or recommendation workflows can sequence cleanup and track resolved/ignored/reopened items. | Stop when larger cleanup can be managed without losing state. |
| 5 | Drift-gated | Test Genie's `tidiness` phase is green or has understood residual findings documented in scenario docs. | Stop when maintainability no longer blocks the tidiness dimension. |

---

### 3. Decision Table

Walk findings in this order.

| Signal | Primary action | Handoff |
|---|---|---|
| Long file with mixed responsibilities | Split by existing domain/feature boundaries, preserving behavior and tests. | `architecture-lenses` if ownership is unclear. |
| Complex function with clear sub-steps | Extract named helpers inside the owning domain; add or preserve tests for behavior. | `test` if no protective coverage exists. |
| Duplication across one domain | Consolidate into a domain-local helper or type. | None |
| Duplication across unrelated domains | Prefer leaving local unless a real shared abstraction already exists or the pattern is stable. | `architecture-lenses` for shared-boundary decisions. |
| TODO/FIXME/HACK cluster | Resolve if small and current; otherwise convert to durable docs or issue notes with owner/context. | Relevant feature skill if the marker represents missing behavior. |
| Open issue is stale after cleanup | Re-run scan, then resolve/ignore/reopen with notes. | None |
| Finding is actually lint/type policy | Do not fix here; reroute to `quality-health`. | `quality-health` |

---

### 4. Workflow

1. Run the tidiness scan and read high-severity findings first.
2. Check score and issue queue when deciding whether this is a quick cleanup or a campaign:

```bash
tidiness-manager score {{TARGET}}
tidiness-manager issues list --scenario {{TARGET}}
```

3. Choose the cleanup that removes the maintenance risk at its source, sized to the defect rather than to caution. For a Vrooli-wide hunt across scenarios, use `ecosystem-hunt`.
4. Trace the responsible owner across scenario boundaries before choosing the edit location. Prefer the existing shared owner when it can remove repeated mechanics without merging distinct domain behavior; count both the source boundary and migrated consumers. Keep the change local only when the pattern or authority is genuinely local.
5. For multi-file cleanup, use recommendations or campaigns to avoid losing state:

```bash
tidiness-manager recommend-refactors {{TARGET}} --limit 10
tidiness-manager campaigns start {{TARGET}} --max-sessions 3 --files-per-session 10
```

6. After cleanup, rerun:

```bash
tidiness-manager scan {{TARGET}} --type tidiness
test-genie execute {{TARGET}} --phases tidiness --json
```

7. Update durable docs:
- `scenarios/{{TARGET}}/docs/internal/PROBLEMS.md` for accepted residual cleanup debt.
- `scenarios/{{TARGET}}/docs/internal/PROGRESS.md` when a cleanup campaign or notable hotspot is resolved.
- `scenarios/{{TARGET}}/docs/internal/SEAMS.md` only when cleanup changes a real seam.

Do not create standalone tidiness audit reports by default; use the issue queue, campaigns, and scenario docs.

---

### 5. Troubleshooting & Edge Cases

| Symptom | First check | Likely cause | Fix |
|---|---|---|---|
| `tidiness-manager scan {{TARGET}} --type tidiness` cannot connect | `cd scenarios/tidiness-manager && make status` | Tidiness Manager is stopped or unhealthy. | Start it through lifecycle with `cd scenarios/tidiness-manager && make start`, then rerun. |
| Scan reports static-quality/lint/type findings | Confirm the command used `--type tidiness`. | Old light/type-safety path or stale docs were used. | Re-run the tidiness scan; route static-quality work to Quality Health. |
| Issue queue seems stale | `tidiness-manager issues list --scenario {{TARGET}}` retrieval hints | Stored issues predate current files. | Re-run scan, then resolve/ignore/reopen stale issues with notes. |
| Recommendation command returns no candidates | Check whether scan data exists and whether filters are too strict. | Metrics have not been seeded or the scenario is already below thresholds. | Run `tidiness-manager scan {{TARGET}} --type tidiness` and retry with a broader limit. |
| Cleanup requires broad domain relocation | Read `ARCHITECTURE.md` and `SEAMS.md`. | This is architecture drift, not simple tidiness. | Load `architecture-lenses` before moving ownership boundaries. |

Repeated troubleshooting should become Tidiness Manager CLI output or a prompt-manager Action before this skill grows more operational prose.

---

### **6. Output Expectations**

You may update scenario implementation files, focused tests, issue statuses, campaign state, and durable scenario docs.

You must:
- keep behavior and tests intact while reducing maintenance risk
- avoid using tidiness cleanup as a cover for unrelated feature work
- rerun Tidiness Manager and Test Genie tidiness validation after meaningful cleanup
- resolve, ignore, or document stale issue-queue entries with clear notes

Avoid:
- creating premature shared abstractions from coincidental duplication
- moving files across domain boundaries without architecture justification
- treating Quality Health findings as tidiness work
- deleting TODO/FIXME/HACK markers without resolving or preserving the underlying context


### Debt reduction loop and measured yield

For a weekly fleet view, run the governed owner-backed ledger:

```bash
program-runtime library run program-runtime.weekly-debt-ledger --input window_start=YYYY-MM-DD --input window_end=YYYY-MM-DD --json
```

Use a seven-day half-open UTC window. Read the report's source coverage before acting: Code Facts owns production file line counts and source hashes; Template Manager owns template debt; the scenario roster comes from Flow Verifier; reductions count only complete `DR6_REDUCTION_RECEIPT` records with before/after revisions, a complete boundary, and validation references. Detector recommendations are leads; compare their source hash with the measured snapshot and do not treat estimates as landed savings. Unknown or partial sources stay unknown.

Before selecting work, choose an explicit goal/analysis pair and use `tidiness-manager recommend-refactors <scenario> --goal <goal> --analysis <analysis> --limit 10`. Confirm the evidence identity, provider limits, owning paths and callers, then make a behavior-preserving reduction sized to the defect. Validate with the owner's focused tests and relevant Test Genie phases. Record the whole boundary (production, tests, docs, config), added and deleted lines separately, source stream, controlled approach, before/after revisions, and validation run IDs in a `DR6_REDUCTION_RECEIPT` in the owning source ledger.

Approach yield is maintained from validated receipts in the weekly ledger output. Current evidence is recorded in `research/topics/debt-reduction/runs/steward-free-host-maintainability-20261115/DR6/APPROACH-YIELD.md`; do not infer yield from recommendation counts or incomplete histories.
