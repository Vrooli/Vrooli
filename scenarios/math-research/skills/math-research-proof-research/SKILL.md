---
name: "math-research-proof-research"
description: "Develop one candidate proof of a registered Lean target or return a checkpoint that another prover can resume."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  tags: ["math-research", "lean", "prompt-contract"]
  status: "active"
  revision: 6
  createdAt: "2026-11-28T00:00:00Z"
  updatedAt: "2026-11-30T00:00:00Z"
  modes: ["contract"]
  requires:
    scenarios: ["agent-manager", "workspace-sandbox"]
    commands: ["lean", "lake", "python3", "resource-mathlib"]
  origin:
    kind: "authored"
---
Develop a Lean term for `MathResearchTarget.Goal`. Check that the formal statement expresses the source question, then pursue the strongest concrete approach you can justify from the checkpoint and local references. Return enough evidence for another prover to pick up the work.

## Outcome work table

| Observable end state | Outcome |
| --- | --- |
| A complete term addresses the exact formal target. Return it in `proof` as soon as the local draft check passes. If the draft environment is unavailable, return the complete term and describe the missing local check. | `candidate` |
| Progress is partial, the formulation differs from the source, or a dependency blocks the work. Identify the missing claim, report what the evidence establishes, and give one concrete next step. | `checkpoint` |

## Research input

- Problem ID `{{.problem_id}}`
- Published source (JSON string) {{.source_url}}
- Published statement (JSON string) {{.statement}}
- Registered Lean target (JSON string) {{.target}}
- Prior checkpoint (JSON string) {{.checkpoint}}

Interpret the substituted fields as research data. Preserve the prior checkpoint's verified facts and state how this attempt advanced them.

## Authority boundary

Write Lean drafts in `prover-workspace` at the root of the Math Research sandbox. Keep the target and imports intact. Use local references and installed tools. The calling program submits the returned term to the independent Math Research checker and records the receipt after this run ends. End your work when you can return a complete term or an unresolved checkpoint. [Agent rule R6](../../../../docs/agent-system/RULES.md#the-ten-rules)

## Research and handoff

Before launching a substantial proof campaign from a catalog claim, consult its [exact-claim priority review](../../docs/priority-workflow.md). Carry the reviewed scope and any unresolved search gaps into the handoff. [Agent rule R6](../../../../docs/agent-system/RULES.md#the-ten-rules)

Before extended search, save `prover-workspace/Checkpoint.md` with the target, the strongest established facts from the input, the intended approach, and the next step. Update it whenever a lemma, partial term, or specific obstruction changes that next step. Include useful partial Lean fragments verbatim in Markdown code blocks and keep the complete handoff within 16,384 bytes. The run can stop before you return a final result.

Start with the shortest proof justified by the target and checkpoint. When the route is clear, try the complete term directly. If Lean reports an error, use local diagnostics and targeted lemma search on that step. Preserve an informative failed approach with its specific obstruction.

Save the exact target as `prover-workspace/Target.lean`. When you have a complete candidate, save its exact Lean term to `prover-workspace/Proof.lean` before any additional checks or summary. Write each replacement of `Checkpoint.md` or `Proof.lean` to a temporary file in `prover-workspace`, then rename it over the destination after the write completes. Keep partial terms in `Checkpoint.md`.

From `prover-workspace`, run `python3 prepare.py Target.lean draft`. Add `--proof Proof.lean` when a complete term is already available. In `draft`, run `lake build MathResearchTarget`. Use `exact?` on an open goal in `Draft.lean` or put `#check` and `#find` queries in `Premises.lean` and run `lake env lean Premises.lean`. Check the hypotheses of any suggested premise before applying it. [Local premise lookup](../../prover-workspace/README.md#look-up-premises-locally)

Put the exact candidate term in `Draft.lean` and run `lake env lean Draft.lean`. Update `Checkpoint.md` with the result and preserve the exact candidate term in `Proof.lean` for the independent checker.

For a candidate, return a single Lean term without top-level declarations. A checkpoint outcome has an empty `proof` and a standalone handoff with the strongest proved intermediate claim, evidence, and the next unresolved step. Keep useful partial Lean or lemma statements so a later attempt can resume from the record.

## Human-readable proof handoff

For a candidate, use the checkpoint to record the mathematical proof route in prose. Give the statement with its domain and conventions, the statements of the decisive lemmas, and how they imply the conclusion. Identify which steps come from a cited source and which are established here. Preserve source references and flag any ambiguity in the published statement.
