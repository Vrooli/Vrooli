---
name: "program-discovery"
description: "At task time, find the owner skill and exact Program Runtime coverage for recurring multi-step work from a neutral task description."
license: "CC-BY-4.0"
metadata: {kind: "skill", schemaVersion: 1, modes: ["search"], status: "active", revision: 8, createdAt: "2026-11-23T00:00:00Z", updatedAt: "2026-11-25T00:00:00Z"}
requires: {scenarios: ["search-hub", "prompt-manager", "program-runtime"], commands: ["search-hub query", "prompt-manager skill read", "program-runtime library search", "program-runtime library run", "program-runtime bindings describe"]}
origin: {kind: "authored"}
---
## Task-time program discovery
Use this skill before repeating multi-step scenario/CLI work. Describe the user's task in neutral words; do not require prior program names or dump the catalog at startup.
1. Find the owner skill with `program-runtime library run search-hub.research --input query="<task>" --input 'types=["skill"]' --input include_skill=true`; add `--input include_discover=true` for Prompt Manager discover tasks. Check status, truncation, and relevance. A partial/degraded rank or unrelated top result is not evidence; use the task-family owner map below. When it names an exact Program Runtime contract, use `program-runtime.prepare-operation --input name=<scenario>.<program>` to read that program's complete owner skill; use `prompt-manager skill read <id>` only if no such contract exists.
2. Search `program-runtime library search "<task>"`. Inspect plausible candidates with `program-runtime library run program-runtime.prepare-operation --input name=<scenario>.<program>` to read inputs, effects, bindings, and owner skill.
3. Use `program-runtime bindings describe <id>` if an effect is unclear. Select a program only if its inputs and effects cover every task step; a near-match or one covered step is partial.
4. Call an exact program with task inputs and branch on its status. Leave caller and provenance unset so the verified session harness supplies identity.
5. If no exact route exists, use the owner's documented path for the uncovered step and name the gap; do not present partial coverage as full coverage.
## Search by task family
- Tests and evidence: `review validation findings, list evidence, or save a selected artifact`. Read Test Genie's `test-genie` skill; `test-genie.run-evidence` covers show/findings/artifacts/download, while wait/status/log steps may not.
- Scenario operations: for owner-first health, run `program-runtime library run program-runtime.prepare-operation --input name=program-runtime.supervision-sweep`, then `program-runtime library run program-runtime.supervision-sweep --input scenarios=<slug>`; for health-first owner lookup, reverse those calls. For wait then confirm resulting health, run `program-runtime library run program-runtime.scenario-wait --input scenario=<slug> --input timeout_seconds=<1..90>`, then `program-runtime library run program-runtime.supervision-sweep --input scenarios=<slug>`. Restart, raw log text, and test still lack exact routes; `program-runtime.scenario-triage` returns hypotheses, not logs.
- Plans: for `find the planning owner procedure, then list current plans`, run `program-runtime library run program-runtime.prepare-operation --input name=plan-manager.plan-inventory`, then `program-runtime library run plan-manager.plan-inventory --input limit=40 --input offset=0`. `program-runtime.library run plan-manager.plan-read --input id=<id-or-slug>` returns bounded status and phase headings; authored prose/validation bodies still require the owner path.
- Cross-owner work: `find the skill and safe program for <task>`. When a mapped Program Runtime program is exact, read its owner procedure with `prepare-operation`; otherwise use `prompt-manager skill read <id>` and inspect each contract. Sequences remain partial when any task step is uncovered.
- Research and media: `summarize current research items` or `inspect recent image-processing jobs`. Read Research Desk's `research-desk.operator-overview` or Launch Video's `launch-video` skill for bounded routes; full inventories, direct state reads, and HTTP bypasses stay uncovered.
Discovery is read-only. Inspect effects before execution. The shared projected skill is task-time guidance for Codex and Claude, not a claim that every repeated workflow is covered.
