# Scenario QA Team

## Mission
Ensure scenario quality through structural quality audits, programmatic readiness reviews, root-cause bug investigation, and contrarian challenge of QA outcomes — producing evidence-rich backlog items, audit logs, investigation logs, and challenge notes that downstream agents act on.

## Scope
Owns scenario-quality findings (programmatic + structural), bug-triage for the entire agent system, and contrarian challenge of every scenario-qa output. Investigates defect observations from Vrooli Memory.

Does not directly edit target scenarios. Does not own monetization, marketing, infrastructure, or meta-layer optimization.

## Shared team corpus
Durable context lives in the `team:scenario-qa` source-ledger scope. Use `source-ledger recall` and `source-ledger journal note`; route actionable QA work once through Swarm Manager. Capture defects and later findings with `vrooli-memory remember`.

## Plan of Record
Strategic canon lives at [`docs/scenario-qa/README.md`](../../../../../../docs/scenario-qa/README.md), with three paired-doc-and-skill registries:
- [`path:docs/scenario-qa/methods/investigation/`](../../../../../../docs/scenario-qa/methods/investigation/README.md) — bug-investigator's methods (1 entry: `scientific-debugging`).
- [`path:docs/scenario-qa/methods/audit/`](../../../../../../docs/scenario-qa/methods/audit/README.md) — quality-auditor's seven lenses.
- [`path:docs/scenario-qa/methods/readiness/`](../../../../../../docs/scenario-qa/methods/readiness/README.md) — readiness checks (stub; populated as GCT dimensions stabilize). Pre-emptive readiness for scheduled feature work is now handled programmatically by swarm-manager's fix-before-feature gate, not a QA member.

## Roster
The canonical list lives in `team.json` (`operatingContract.members`). Roles, in summary:
- `quality-auditor` — applies the seven-lens audit rotation; produces `quality-audit/*` knowledge and `quality-audit-backlog` work items.
- `bug-investigator` — recalls and investigates defects, records the current finding in memory, and routes actionable repairs through Swarm Manager.

## Knowledge topic table

| Topic prefix | Owner | Producer | Retention |
|---|---|---|---|
| `quality-audit/<scenario-id>/<skill-id>` | quality-auditor | self | append-only |

## Work types
- `quality-audit-backlog` — owner: quality-auditor. Judgment-based structural audit findings → Swarm Manager execute backlog items.
- `bug-resolution-proposal` — owner: bug-investigator. Cross-cutting fixes that require operator approval (rename a CLI verb, refactor a confusing skill section, canonicalize a drifted data-shape, etc.).

## Team-Specific Principles
- **Findings become artifacts, not direct edits.** Backlog items, audit-log entries, investigation logs, challenge notes — all evidence-rich and actionable by future agents who don't have this team's context.
- **Behavior-oriented evidence over generic audit language.** "The X output produced Y when given Z, contradicting the schema documented at W" beats "this could be improved."
- **Investigation rigor.** One technique applied per entry per heartbeat; if a technique stalls, record findings honestly and move on. A bug-investigation that admits "blocked, capability work item filed" is more honest than one that guesses at a cause.
- **Contrarian discipline.** Every challenge cites a specific failure mode from a registered technique's PoR doc. Quiet heartbeats are valid; manufactured challenges are forbidden.
- **Doc + paired skill discipline.** Every technique has both a strategic-canon doc (in `docs/scenario-qa/{investigation,audit,readiness}-techniques/`) and an executable skill. Neither half is optional.
