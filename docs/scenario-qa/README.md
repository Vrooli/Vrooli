# Scenario QA — Plan of Record

This folder is the **plan-of-record** for Vrooli's scenario-quality discipline: structural quality audits, programmatic readiness reviews, root-cause bug investigation, and contrarian challenge of QA outcomes. It's maintained by the `scenario-qa` team and consumed by its members every heartbeat.

The team's live operating rules are at [`scenarios/prompt-manager/store/teams/scenario-qa/shared/TEAM.md`](../../scenarios/prompt-manager/store/teams/scenario-qa/shared/TEAM.md). This folder is the strategic-canon side; that file is the runtime contract.

See [`docs/agent-system/README.md#who-may-edit`](../agent-system/README.md#who-may-edit) for the pattern definition.

## Start here for agents

Use this README first, then choose the file or sub-hub that matches the work:

| Question | Start with |
|---|---|
| How do I capture or find a defect? | [Vrooli Memory](../../scenarios/vrooli-memory/README.md) |
| Which investigation method applies to this bug? | [`methods/investigation/README.md`](methods/investigation/README.md) |
| Which audit lens applies to this scenario? | [`methods/audit/README.md`](methods/audit/README.md) |
| Which programmatic readiness check applies? | [`methods/readiness/README.md`](methods/readiness/README.md) |
| What is the team's whole operating contract? | [`operating/OPERATING_MODEL.md`](operating/OPERATING_MODEL.md) |
| What is the team's mission and member roster? | this README §"Team shape" + `shared/TEAM.md` |
| How does a bug enter scenario-qa? | this README §"Cross-team flow" |

## Team shape

Scenario QA has two operating lanes:

| Member | Role | Primary signal |
|---|---|---|
| `quality-auditor` | Judgment-based structural audits using a rotation of audit lenses | `topic[example]:quality-audit/<scenario-id>/<skill-id>` knowledge entries |
| `bug-investigator` | Investigates defect observations, updates current findings, and routes work | Vrooli Memory defect and resolution summaries |

> **Pre-emptive readiness moved into swarm-manager.** A former QA member swept idle scenarios and filed fix items before feature work. That ordering is now a deterministic swarm-manager gate (`fix_before_feature` setting) plus the policy-governed backlog auto-filer (`auto_filer` settings) for optional maintenance intake; regressions on scheduled scenarios are caught just-in-time by execution finalization's before/after baseline diff. See the swarm-manager execution docs.

Work types owned by the team:

| Context | Owner | Purpose |
|---|---|---|
| `quality-audit-backlog` | quality-auditor | Judgment-based structural audit findings → Swarm Manager execute backlog items |
| `bug-resolution-proposal` | bug-investigator | Cross-cutting fixes that require operator approval (e.g., rename a CLI verb because three bugs trace to its ambiguous name) |

## Folder map

| File / folder | Purpose |
|---|---|
| [`operating/OPERATING_MODEL.md`](operating/OPERATING_MODEL.md) | Team-level operating contract: loops, operating graph, topic catalog, decisions, inputs, outputs, feedback loop, and validation path. |
| [`methods/investigation/`](methods/investigation/) | Strategic canon for techniques the bug-investigator applies. One paired doc + skill per technique (mirrors `path:docs/marketing/methods/post-techniques/`). |
| [`methods/audit/`](methods/audit/) | Strategic canon for `quality-auditor`'s seven audit lenses. Same paired doc + skill discipline. |
| [`methods/readiness/`](methods/readiness/) | Strategic canon for readiness-dimension checks. Stub — populated as GCT dimensions stabilize. Pre-emptive readiness ordering is now enforced by swarm-manager's fix-before-feature gate, not a QA member. |

## Cross-team flow

Any agent can capture a defect with `vrooli-memory remember` and include the affected scenario, environment, and available evidence. Use `vrooli-memory recall --category "bug reports" "<topic>"` for current findings and `vrooli-memory recall zoom <node-id>` for source evidence.

The Bug Investigator uses durable notices to identify observations worth reviewing. It checks the current account and evidence, records the case's owner and next action, and appends findings or corrections to memory. Actionable fixes go through Swarm Manager. Keep scope and unresolved conditions explicit when recording a fix.

## Editing rules

- **Agents never write to these files directly.** All edits come through operator-approved decisions.
- **Edit context.** Use `meta-self-improvement` for changes to investigation and audit techniques. Rotation skill edits use the standard skill workflow.
- **Operator executes edits** on decision acceptance. Commit messages cite the decision id.
- **Drafts are not canon.** Synthesis-in-flux content belongs in typed knowledge topics until an approved work item promotes it; files in this folder are stable PoR.

## Doc + paired skill discipline

All three technique registries (`methods/investigation/`, `methods/audit/`, `methods/readiness/`) follow the same mandatory rule from [`docs/marketing/catalogs/post-types/README.md`](../marketing/catalogs/post-types/README.md):

> Every entry ships as `doc + paired skill`. This is a hard rule, not a recommendation. Neither half is optional, and neither half replaces the other. The doc holds *reasoning*; the skill holds *procedure*. A doc with no skill is a stale shrine. A skill with no doc is brittle.

Enforced by the canon coherence test at `scenarios/prompt-manager/test/agent_system_canon_test.sh`.

## Cross-references

- `docs/agent-system/RULES.md` — the 10-layer model the audit skill uses to evaluate scenario-qa members. The `skillless canon` smell motivated the `methods/audit/` registry's seven paired PoR docs.
- `scenarios/prompt-manager/docs/internal/TOPICS.md` — registry of every active topic prefix; scenario-qa entries live there.
- `path:docs/marketing/methods/post-techniques/README.md` — the gold-standard reference this folder's three registries replicate.
- `path:scenarios/swarm-manager/` — downstream consumer of the team's backlog items.

## Future PoR work

Flagged here so future operator-curated decisions can promote them when the substrate calls for it:

- **Quality principles.** A `PRINCIPLES.md` codifying the team's quality philosophy (behavior-oriented evidence, root-cause-over-symptom, contrarian-by-default). Workshop-pending; a few iterations of contrarian challenge-notes will surface the right principles.
- **Scenario-classification heuristics.** A `SCENARIO_CLASSES.md` declaring how scenarios are bucketed for QA priority (revenue-critical, capability-uplift, internal-tool, archived). Drives queue policy for both readiness reviews and quality audits.
- **`topic[future]:qa-inbox/*` and `topic[future]:audit-inbox/*` operator-fed inboxes.** Today there is no producer for these prefixes; adding them would create `orphan_input`. If `vision-walk-prep` or another future producer adds them as output, the `quality-auditor` member gains an intake to drain.
- **Full readiness registry (`methods/readiness/`).** Stub README only today; entries graduate once GCT readiness dimensions stabilize.
- **Future investigation techniques.** `scientific-debugging` is the only registered technique at landing time. Candidates surfaced by the bug-investigator's audit log: bisect-debugging, minimal-reproduction, differential-trace, comparative-environments, 5-whys, fishbone analysis. Each enters via `meta-self-improvement` decision.
- **Future audit techniques.** Beyond the seven existing skills: performance-audit, security-audit, deprecation-audit, accessibility-audit, observability-audit. Same graduation flow.
