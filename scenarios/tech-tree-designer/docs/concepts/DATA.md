# Atlas data model

Track a decision across views, edits and operator sessions without losing the identity of the evidence.

## Storage Overview

Atlas stores the shared data in installation-local SQLite through the scenario database router. Browser navigation, preferences and shortcuts are local. A copy of a world is a design snapshot.

## Data Ownership

`(world ID, revision, kind, ID)` locates a record, including a tombstoned record in its prior revision. A fork retains the source world and source revision. Compare records across forks by origin and contents, never by the coincidence of names. A scenario slug, a plan tile ID, a proposal reference and a capability in the source ontology occupy separate namespaces.

## Schema Map

| Record | Meaning |
|---|---|
| tile | Placement, type, parent, sort key, description and planning boundaries. An archived placement remains in history. |
| connection | Proposed or accepted relation between a target and a source system. A provider can contribute to multiple responsibilities. |
| decision | Disposition, rationale and source context, including cross-world comparisons. |
| release | A potential implementation, its dependencies, providers, cost and timing assumptions. |
| market, market-link | A budget and its allocations. A shared pool appears once in a union. Missing paid evidence and a recorded zero differ. |
| contract, simulation | Operation description and a finite virtual run. A changed context can invalidate a previous run. |
| release-check | Producer, reader revisions, joint check and bounded observations for one scoped change. |
| thought, belief, evidence, resolution, outcome | Original input and its interpretation, support, dissent and subsequent result. Do not replace the original with a summary. |
| brief | A scoped handoff and evidence return. A reviewer name by itself does not authenticate a participant. |

A release and its tile may intentionally share an ID. They remain separate records. A relationship belongs in a link record. Duplicating a placement to show reuse inflates the count and should be avoided. Use provider links and release dependencies instead.

## Migrations And Compatibility

The additive bootstrap preserves existing ontology and protocol tables. New seed worlds have stable distinct keys. Never refresh a seed by overwriting a world already used for decisions.

A world commit is conditional on the entire source revision. All operations share one request ID and one change message. The service rejects invalid identities, missing anchors and cycles. Request bytes and change count have independent limits. Retry a lost acknowledgement with the same request identity and content. If intervening edits changed the expected revision, inspect the latest cut and author a new change.

## Import / Export

Reads are paginated. Keep the query and cursor together. Replacing the query requires a new cursor. Exports of an entire world are private data. They include thought text, decisions and references. A world export is distinct from a complete SQLite backup. Use the database’s snapshot operation for a coherent backup, including active WAL changes. Validate restoration in a separate database before changing an installation.

## Evidence dates

The release assessor checks the declared subject, environment, reader revision and observation window. A cutoff filters observations inside an already selected world revision. It does not reconstruct what had been committed at that date. For historical analysis first select a then-available world revision, then apply the time filter. Keep unknown, stale, contradicted and failed cases distinct. No observation grants deployment authority.

## Retention And Deletion

Removing a record from the current cut preserves its historical bytes. Archive and branch controls have different consequences. Keep receipts, source references and content needed for older versions. There is no automatic promise of erasure or remote backup.

## Privacy Notes

A scoped handoff is appropriate for a specific collaborator. World downloads include private drafts, reasoning and evidence. Avoid secrets in names, logs and revision messages. Review speech-service settings before dictating confidential material.

## Cross-References

[Workspace contract](../reference/WORLDS.md) · [Security](../internal/SECURITY.md) · [Runbook](../operations/RUNBOOK.md)

### Observation scope

When a reader observation is made, record its scope with the target ID, producer, producer operation and a copy of the full readers array. Assessment compares participant IDs, owners, operations, joint flags and revisions as a set. Changing any of them excludes earlier observations, including the joint result. A legacy observation without this scope remains visible for investigation. A fresh observation is required to qualify the revised scope.
