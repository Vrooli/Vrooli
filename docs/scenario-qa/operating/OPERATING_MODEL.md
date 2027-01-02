# Scenario QA Operating Model

**Status:** initial contract canon. This document defines how `scenario-qa` works as a coherent system: readiness review, structural audit, defect investigation, contrarian review, downstream backlog routing, and learning loops.

The current document adopts the generic team operating-model shape from `path:scenarios/prompt-manager/docs/internal/OPERATING_GRAPHS.md`. It is intentionally paired with `path:docs/marketing/operating/OPERATING_MODEL.md` as a second, structurally different proving ground for operating-model validation.


Durable corpus belongs to the Source Ledger scope team:scenario-qa. Members file each actionable finding once through the unified Swarm Manager work feed; operator disposition is read from that same work item.
## Mission

Scenario QA turns observed quality signals into evidence-rich findings, investigation reports, challenge records, and downstream backlog work items. The team protects scenario quality without editing target scenarios directly.

Scenario QA does not own product prioritization, monetization strategy, marketing voice, infrastructure strategy, or direct implementation work. It investigates and routes; downstream execution happens through accepted work items, swarm-manager backlog, or explicit capability gaps.

**Objective served.** `I1` — capability compounding: a scenario only becomes a permanent capability if it is actually sound, and this team is what makes "permanent" true rather than asserted (`path:docs/director-swarm/strategy/OBJECTIVES.md`).

**Outcome contribution.** Primary: **The Hive** (scenario ecosystem) — structural audits and readiness reviews set which scenarios are headliner-ready. Supporting: **The Forge**, by reducing the defect rework that slows goal throughput. The swarm-tier map of which team moves which outcome lives in `path:docs/director-swarm/evidence/OUTCOMES_CHARTER.md` §"Team contribution map"; this paragraph is this team's own statement of it.

## Scope

Scenario QA owns:

- programmatic readiness-review evidence for existing scenarios;
- judgment-based structural audits using registered audit techniques;
- defect investigation using Vrooli Memory recall and evidence;
- root-cause findings and scoped corrections in Vrooli Memory;
- QA-specific challenge reports and challenge-resolution records;
- QA backlog work items routed to downstream execution;
- capability-work work items when quality work is blocked by missing tools, access, or scenario support.

Scenario QA does not directly patch target scenario code. It may create evidence-rich backlog items or work items that cause another team, swarm-manager execution, or a future capability to do the work.

## Operating Loops

Scenario QA has three loops:

1. **Audit loop** — apply judgment-based audit techniques, record `quality-audit/*`, and raise backlog work items when the finding warrants execution.
2. **Defect loop** — review pending notices, recall current findings, zoom into evidence, and append what changed. Route actionable fixes once through Swarm Manager.
3. **Learning loop** — turn repeated investigation/audit lessons into technique updates, capability gaps, or meta-optimization improvements.

The loops may run independently. An audit can raise no work item; the contrarian can stay quiet when outputs are clean.

> **Pre-emptive readiness is no longer a QA loop.** A former *readiness loop* swept idle scenarios with programmatic checks and filed fix items before feature work. That ordering moved into swarm-manager as a deterministic gate (`fix_before_feature`) plus optional policy-governed maintenance intake through the backlog auto-filer (`auto_filer`); regressions on scheduled scenarios are caught by execution finalization's before/after baseline diff.

## Operating Graph

This graph tracks team topics and downstream work. Defect observations and findings use [Vrooli Memory](../../../scenarios/vrooli-memory/README.md).

<!-- prompt-manager-graph:
id: scenario-qa-operating-model
scope: team
team: scenario-qa
mode: contract
actor_alias.operator: external:operator
actor_alias.Vrooli Memory: external:vrooli-memory
actor_alias.work owners: none
-->
```mermaid
flowchart LR
  %% @node BACKLOG process:swarm-manager-backlog-routing
  BACKLOG([Swarm Manager backlog routing])
  %% @node BI member:bug-investigator
  BI[Bug Investigator]
  %% @node DOCSSCENARIO por:docs/scenario-qa/README.md
  DOCSSCENARIO[/docs/scenario-qa/README.md/]
  %% @node DOCSSCENARIO2 por:docs/scenario-qa/governance/adoption-validation.md
  DOCSSCENARIO2[/docs/scenario-qa/governance/adoption-validation.md/]
  %% @node DOCSSCENARIO3 por:docs/scenario-qa/governance/changelog.md
  DOCSSCENARIO3[/docs/scenario-qa/governance/changelog.md/]
  %% @node DOCSSCENARIO4 por:docs/scenario-qa/governance/editing.md
  DOCSSCENARIO4[/docs/scenario-qa/governance/editing.md/]
  %% @node DOCSSCENARIO5 por:docs/scenario-qa/operating/OPERATING_MODEL.md
  DOCSSCENARIO5[/docs/scenario-qa/operating/OPERATING_MODEL.md/]
  %% @node GAPROUTE process:work-item-routing
  GAPROUTE([Capability work routing])
  %% @node META_IN team:meta-optimization
  META_IN[[Meta Optimization]]
  %% @node OP external:operator
  OP([Operator])
  %% @node QA member:quality-auditor
  QA[Quality Auditor]
  %% @node QUALITYAUDIT topic:quality-audit/*
  QUALITYAUDIT[(quality-audit/*)]
  %% @node QUAUD topic:quality-audit/<scenario-id>/<skill-id>
  QUAUD[(quality-audit/<scenario-id>/<skill-id>)]
  %% @node MEM external:vrooli-memory
  MEM([Vrooli Memory])
  %% @node SWARM external:swarm-manager
  SWARM([Swarm Manager])

  OP --> QA
  MEM --> BI
  BI --> BACKLOG
  QA --> QUALITYAUDIT
  BACKLOG --> SWARM
  GAPROUTE --> META_IN
  QUAUD --> QA
```

## Topic Catalog

| Topic family | Status | Owner / primary writer | Primary readers | Purpose |
|---|---|---|---|---|
| `topic:quality-audit/*` | live | member:quality-auditor | member:quality-auditor | Judgment-based structural audit finding produced with a registered audit technique. |
| `topic:quality-audit/<scenario-id>/<skill-id>` | live | member:quality-auditor | member:quality-auditor | Judgment-based structural audit finding produced with a registered audit technique. |

## External Inputs / Triggers

| Producer / trigger | Entry surface | Drainer | Routing rule |
|---|---|---|---|
| Operator | direct member context for audit work | quality-auditor | Existing scenarios can be audited on operator request; planned scenarios without directories are out of scope. |
| Vrooli Memory | `external:vrooli-memory` | bug-investigator | Recall the current account and review evidence before routing work. |

## Outputs / Downstream Consumers

| Output | Surface | Consumer | Purpose |
|---|---|---|---|
| Structural audit evidence | `quality-audit/*` | quality-auditor, swarm-manager | Evidence base for quality-audit work. |
| Defect findings and corrections | `external:vrooli-memory` | member:bug-investigator | Scope, evidence, status, owner, and next action. |
| Actionable repair | `external:swarm-manager` | external:swarm-manager | Accepted, executable work linked to investigation evidence. |

## Feedback / Capability Improvement Loop

Scenario QA improves itself through three routes:

1. **Defect findings** — capture observations in `external:vrooli-memory`. The investigator appends later evidence, updates case ownership, and files one work item when needed.
2. **Technique promotion** — repeated investigation or audit lessons from `topic:quality-audit/*` become team-scope evidence and unified Swarm Manager work items.
3. **Capability gaps** — capture missing tooling or QA infrastructure in `external:vrooli-memory`. Route agreed outcomes through Swarm Manager.

System-level friction that is not broken behavior should use meta-optimization's `report-friction` flow. Scenario QA should not absorb general process friction into bug reports.

## Roles

> Pre-emptive readiness review is no longer a QA member role. The ordering ("fix before feature") is enforced programmatically by swarm-manager's `fix_before_feature` gate, and latent issues can be surfaced by the optional `auto_filer` maintenance intake loop consuming GCT directly, not a QA member's knowledge topics.

### Quality Auditor

Owns judgment-based structural audits. It uses registered audit techniques, writes `quality-audit/*`, and raises `quality-audit-backlog` for material findings.

### Bug Investigator

Uses recall and zoom to verify defects, records current findings and evidence in memory, and routes actionable repairs through Swarm Manager.

### QA Contrarian

Owns challenge discipline. It reads QA outputs and work items, writes challenge reports and resolution records only for concrete failure-mode hits, and does not generate positive-action proposals.

## Current Implementation Gaps

1. `quality-audit/*` should remain a terminal evidence output in the graph. Its downstream execution path is through work items, not direct topic consumption.
2. `capability-work` is now declared in the scenario-qa team contract so the operating graph can model missing QA capability explicitly. Other teams using `capability-work` should follow the same explicit-contract pattern.
3. The `methods/readiness/` registry is still a stub. Readiness-dimension techniques should graduate into paired docs and skills as GCT dimensions stabilize; pre-emptive ordering itself is handled by swarm-manager's fix-before-feature gate, not a QA member.
4. Future operator-fed `qa-inbox/*` and `audit-inbox/*` topics remain out of the contract until a producer exists.
5. `bug-resolution-proposal` and `quality-backlog-proposal` accepted effects should eventually resolve against concrete downstream backlog implementation contracts, not only prose surfaces.

## Adoption / Validation

Use this document as the second operating-model proving ground after marketing:

1. Keep this document and `path:docs/scenario-qa/README.md` as scenario-qa's team-level plan-of-record.
2. Keep `path:scenarios/prompt-manager/store/teams/scenario-qa/team.json` registered against this model.
3. Keep member `topics.json` files aligned with the operating graph relationships.
4. Run `prompt-manager graph operating-model validate --team scenario-qa --id scenario-qa-operating-model`.
5. Run `prompt-manager graph operating-model diff --team scenario-qa --id scenario-qa-operating-model`.
6. Run `prompt-manager graph operating-model coverage --team scenario-qa --id scenario-qa-operating-model`.

Do not make scenario-qa a marketing-shaped team. This model exists to prove the operating-model shape works for defect, audit, readiness, challenge, and downstream backlog flows.
