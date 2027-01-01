# One workspace, three perspectives

Atlas separates selection, explanation and authority. The current world identifies a versioned design. A tile gives a placement in that design. The provider on a connection has an independent source identity. Moving a tile, confirming that someone is responsible for it and observing successful behavior are three different changes.

## Scenario Shape

| Question | Read from | Writes go to |
|---|---|---|
| What belongs here? | Plan and a selected world revision | Atlas world, by conditional commit |
| What do we have? | Systems inventory, local manifests and Scenario Dependency Analyzer | Source owner |
| Who could supply it? | Connect candidates, operations and competing mappings | Connection and decision records or a proposal |
| What would we build? | Systems planned dependencies and contract sketches | Release, market and contract documents |
| Why do we believe it? | Original thought, beliefs, evidence, outcome and captured context | Versioned records in the same world |
| Can the producer change alone? | Assessment over exact reader observations and a joint check | Reviewed inputs and independent owner evidence |
| What would a change affect? | Review workspace, immutable artifact pins and base checks | Qualified owner operation and separate receipts |

## Interfaces

The Go process mounts each generated Connect service in the existing HTTP server. The same routed database backs world documents, proposals, planned schemas and source ontology. Local development tests can select their test pool through the existing development router. Never open an ad hoc database inside a handler.

## Storage Rules

The world service uses version intervals and content-addressed bytes. Readers continue at a pinned cut. Writers submit one request ID and one expected revision for the whole batch. A repeated identical command is recoverable. A different body under that ID or a stale precondition must fail. A fork records its independent ancestry. A historical read does not reset a shared pointer. Changing an entity that another decision relied on requires reconsideration.

## Ecosystem Fit

The browser joins this snapshot with an independently dated inventory. A failure in one source leaves authored work accessible. When an inventory refresh fails in a running session, mark the last result stale. The first visit has no previous result to use. The standalone handler study carries its own partial graph and source pins. It cannot become live evidence when the inventory refreshes.

## Domain Module Pattern

- `api/internal/atlas` and `api/handlers/atlas` implement the local revision boundary. `graph`, `planning`, `ontology`, `assessment` and `review` own their respective operations. Static RPC metadata is registered in `api/internal/modules`.
- `ui/src/atlas/AtlasApp.tsx` connects the URL, selection, workspace and lazy views. `model.ts` defines the display projection. `client.ts` handles pins and paging. `plan/hierarchy.ts` builds the shared index. View changes do not mutate a world.
- `cli/manifest.json` binds commands to generated services. The manifest and endpoint list are checked together. Use the scenario lifecycle to rebuild the installed CLI.
- `formal/` carries the mathematical checks. `test/field/` reproduces the cross-owner experiment. These validate narrower claims than deployment or financial success.

See [the data model](DATA.md), [operator journeys](FLOWS.md) and [integration boundaries](INTEGRATIONS.md).

## Contract Rules

Keep the command, generated endpoint and typed caller bound to the same service method. Distinguish transport success from an affirmative claim. The field replay compares structured output across all three. A revision or identity mismatch must stop the decision.

## Intentional Deviations

Use a shared document store for related design records so a multi-record edit is atomic. Keep compiler data, artifact review and the source ontology in their owner domains. The projection can be rebuilt. It cannot silently replace authoritative records.

## Cross-References

[Domains](DOMAINS.md) · [Schema](DATA.md) · [Service boundaries](../internal/SEAMS.md)
