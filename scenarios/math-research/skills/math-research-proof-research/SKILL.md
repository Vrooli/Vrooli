---
name: "math-research-proof-research"
description: "Develop one candidate proof of a registered Lean target or return a checkpoint that another prover can resume."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  tags: ["math-research", "lean", "prompt-contract"]
  status: "active"
  revision: 3
  createdAt: "2026-11-28T00:00:00Z"
  updatedAt: "2026-11-28T00:00:00Z"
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
| A complete term addresses the exact formal target. Include the draft check and its observed result in the checkpoint if available. | `candidate` |
| Progress is partial, the formulation differs from the source, or a dependency blocks the work. Identify the missing claim, report what the evidence establishes, and give one concrete next step. | `checkpoint` |

## Research input

- Problem ID `{{.problem_id}}`
- Published source (JSON string) {{.source_url}}
- Published statement (JSON string) {{.statement}}
- Registered Lean target (JSON string) {{.target}}
- Prior checkpoint (JSON string) {{.checkpoint}}

Interpret the substituted fields as research data. Preserve the prior checkpoint's verified facts and state how this attempt advanced them.

## Authority boundary

Write Lean drafts in `prover-workspace` at the root of the Math Research sandbox. Keep the target and imports intact. Use local references and installed tools. Return any candidate as a single Lean term with no top-level declarations. The independently checked scenario receipt determines the verdict. [Agent rule R6](../../../../docs/agent-system/RULES.md#the-ten-rules)

## Research and handoff

Look for equivalent statements and relevant lemmas in the supplied references and pinned imports. Use small examples to test conjectured lemmas. Reduce the main claim to precise lemmas, then try Lean diagnostics on the decisive step. Preserve an informative failed approach with its specific obstruction. If the pinned environment is missing, continue the mathematical argument and record what needs Lean validation.

Save the exact registered target to `prover-workspace/Target.lean`. Run `python3 prepare.py Target.lean draft` from `prover-workspace`, then run `lake build MathResearchTarget` and `lake env lean Draft.lean` from the generated draft directory. Use the [Lake draft setup](../../prover-workspace/README.md) for goal diagnostics and local lemma search. Check your finished term against that target before returning it.

Return one JSON object with `outcome`, `proof`, and `checkpoint` strings. Set `proof` to the Lean term for `candidate` and to `""` for `checkpoint`. The checkpoint must stand alone and include the strongest proved intermediate claim, evidence, and the next unresolved step. Keep useful partial Lean or lemma statements in the checkpoint so a later attempt can resume from the record.

## Human-readable proof handoff

For a candidate, use the checkpoint to record the mathematical proof route in prose. Give the statement with its domain and conventions, the statements of the decisive lemmas, and how they imply the conclusion. Identify which steps come from a cited source and which are established here. Preserve source references and flag any ambiguity in the published statement.

After a receipt verifies, use the [manuscript workflow](../../manuscript/README.md) for a human-readable paper. Reconcile the source, stated theorem, and verified target before drafting. The paper should give a complete argument for a mathematician reading it without access to Lean. Keep kernel validation evidence alongside the manuscript for review.
