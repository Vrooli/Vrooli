---
name: "formalize-to-simplify"
description: "Write a subsystem's smallest typed model and its proofs first, point every reader at it, and delete every local copy, so code, duplication and agent attention all shrink. For subsystems with facts in several homes, links guessed from text, rules restated in many files, or agents re-deriving facts a tool could compute."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice","architecture"]
  tags: ["practice", "formal-methods", "lean", "ssot", "debt-reduction", "simplification"]
  icon: "sigma"
  status: "active"
  targetDimensions: ["structure","docs"]
  defaultScope: "work-scope"
  revision: 1
  createdAt: "2026-12-05T00:00:00Z"
  updatedAt: "2026-12-05T00:00:00Z"
  requires:
    commands: ["python3"]
  origin:
    kind: "authored"
---
## Practice focus: Formalize to simplify

Model the subsystem's meaning once, with types and proofs, then make that model the only source every reader and agent uses, and delete what it replaces. The result counts only if the code gets smaller, each duplicated fact has one home, and agents read computed facts instead of reasoning them out again.

Required reading:
- `path:docs/agent-system/RULES.md` (R6 planted faults, R7 one home per fact and "a rule a tool can enforce becomes the tool", R8 fix the class)
- `path:tools/plan-kernel/README.md` (shared types: `Ref`, `DayRange`, quantities with unknown, basis grades, event readers, the supervision ladder)
- `path:tools/lean-runner/README.md` (the one way to run Lean: pin, audit, `imports=`)
- `path:scenarios/research-desk/docs/concepts/MODEL.md` (a worked model: one evaluator, Lean certificate, computed status)

## Boundary

| In scope | Use instead |
|---|---|
| A fact with two or more homes; a link resolved by regex or word overlap; a rule restated in several files; a view that recomputes an engine; agents spending attention on facts a tool could compute | — |
| One scenario's structure (zones, seams, local invariants) | `architecture-lenses` |
| Dead code with no duplicated meaning | `code-cleanup` |
| Open-ended hunts across Vrooli | `ecosystem-hunt` |

## Method

Do the steps in order. Each step names its output.

| Step | Do | Output |
|---|---|---|
| 1 Inventory | List each entity: homes, schema (or none), id scheme, readers. Count re-declarations, guessed links and tolerant parsers. Measure the bytes the subsystem's size rule counts. | Entity table and counts in the work home |
| 2 Kernel | Choose the smallest set of types that covers the entities. Use `tools/plan-kernel` types before you declare a new one. Links are typed refs. Unknown is a value, never zero. One scale per grade. | Type list with the copy each type replaces |
| 3 Meaning in Lean | Write definitions and invariants, not only arithmetic replay: totality of decision rules, unknown propagation, cross-level bounds such as "a parent is no earlier than its children". Run it through `tools/lean-runner` with a certificate per evaluation. | Lean file, theorem list, certificate writer |
| 4 Schema and loader | Derive the JSON Schema from the kernel (copy `REF_PATTERN`; a test pins equality). The loader refuses data that does not fit and records a fault. A renamed field never becomes an empty list. | Schema, loader, fault record |
| 5 Migrate | Write an idempotent migration with `--check`. Run it inside a fence against live data, not staged copies. Round-trip render and diff: only listed changes may differ. Append-only history files are read through adapters, never rewritten. | Migration report, archive of replaced files |
| 6 Point readers, delete copies | Point every reader at the kernel or evaluator. Delete each local copy in the same install that adds its replacement. | Deletion list; net bytes |
| 7 Project | Every view (report, agent input, CLI) draws the one evaluator. A test pins that views agree. The agent input carries the computed facts within its allowance, and upkeep becomes counts with a pointer. | Agreement test; agent input size |
| 8 Prove | Pin each behaviour with a test that fails on the old code. Break the new code once per behaviour and show that a test fails (R6). For arithmetic, run a differential over stored inputs. Compare the full suite's failure set, base against stage. | Test counts, drills, differential |

## Gates

| Gate | Passes when |
|---|---|
| Smaller | Net counted bytes fall. Byte gaming (minify, short names, stripped comments) is not a fall. |
| One home | Each re-declaration found in step 1 is gone, or listed as debt with its blocker |
| No guessing | No link is resolved by regex or word overlap. An unresolvable link is a recorded `unresolved` item with an owner. |
| Byte-stable proofs | Stored receipts still replay. Never edit a checker that stored receipts replay against: add a new checker, or re-issue receipts with the old bytes archived. |
| Attention flat | Agent input and guide bytes do not rise. A rule a tool now enforces leaves the prose. |
| Proven | Each new test fails on the old code. At least one drill per behaviour. Failure set no worse. |

## Anti-patterns

- A second calculator in a view, which drifts from the engine.
- A tolerant parser that returns nothing on a renamed header.
- A new Lean file that copies the kernel's shared rules instead of importing `Kernel.lean`.
- A schema pattern typed by hand instead of copied from the kernel.
- Lowering an ambition or thinning a report to meet a size budget.

## Output

- A work home holding `CHARTER.md` (the operator's words verbatim, the chunk, acceptance, bounds), `LEDGER.md` (every step with evidence), the staged files with live base hashes, and the pre-install archive.
- Install behind the subsystem's fence. It refuses on base drift and rolls back on failure.
- After install, run the subsystem's rules and test gate, then observe one live run on the new code.

## Troubleshooting & Edge Cases

| Situation | Do |
|---|---|
| Two writers edit a staged file's live copy | The install refuses on drift. Merge three ways against the staging base, then re-stage. |
| A checker change would alter stored proof hashes | Keep the old checker frozen. Put new rules in a new file that imports the kernel. Record the remaining duplication as debt tied to receipt re-issue. |
| The model exposes missing data (unknown everywhere) | Do not invent values. The decision ladder's first rung is "measure". Route the measurement to the owner the model names. |
| A deletion removes content an operator reads | Stop. Get the operator's decision with a side-by-side comparison before you remove it. |
