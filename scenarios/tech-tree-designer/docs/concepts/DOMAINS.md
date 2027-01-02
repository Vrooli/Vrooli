# Product domains

The shared selection combines one design world, target, system and optional operation. Each domain has one owner.

## Domain Inventory

| Domain | Responsibility | Primary Archetype | Owns Data | Surfaces | Source Paths | Status |
|---|---|---|---|---|---|---|
| health | Verify runtime readiness | infrastructure | No | API, CLI, Settings | `api/handlers/health` | Active |
| graph | Query manifest declarations, import observations and planned overlays | reporting | Source references | API, CLI, Systems and Connect | `api/internal/graph` | Active |
| planning | Author and compile multi-file protocol drafts | validation | Planned packages and files | API, CLI, Planned contracts | `api/internal/planning` | Active |
| ontology | Maintain source capabilities and coverage | mutation | Capabilities, edges and fulfillments | API, CLI, Settings | `api/internal/ontology` | Active |
| atlas | Capture a versioned design and its knowledge | service | Worlds and document history | API, CLI, all three perspectives | `api/internal/atlas` | Active |
| review | Check immutable selections and reconcile effects | orchestration | Proposals and receipts | API, CLI, Design proposals | `api/internal/review` | Active |
| assessment | Scope evidence to producer and readers | validation | Recorded handler study | API, CLI, Release assessment | `api/internal/assessment` | Active |

## Decision ownership

| Domain | Owner | Distinction to preserve |
|---|---|---|
| World | AtlasService | Revisions and original documents survive reloads and forks. |
| Inventory | GraphService | Local manifests are declarations. SDA supplies observed imports and errors. Stale or absent observations remain visible. |
| Source ontology | OntologyService | Existing capabilities, overlays, exclusions, focus and fulfillment links remain accessible. A captured world can evolve independently. |
| Planned schemas | PlanningService | Proto source and compiler diagnostics are a planning artifact. Validation does not establish that consuming code works. |
| Proposals | ReviewService | A selection pins revisions and relevant bases. Entries have their own receipts and recovery states. |
| Release assessment | AssessmentService | The read-only answer concerns one subject, its specified readers and the recorded evidence. |
| Local investigation | Atlas documents and insight projection | Questions, supporting evidence and decisions evolve independently of build status. |
| Planning mathematics | Strategy projection and formal checks | Dependency feasibility, economic assumptions, bounded comparisons and their formal scope stay separate from billing and deployment. |

See [the service bindings](../reference/api-endpoints.md) and [practical flows](FLOWS.md).

### health

The health handler reports service and database status. It does not attest to the accuracy of a proposed world.

### graph

The graph service reads external observations and the scenario registry. Work on a contract between two apps requires its own evidence.

### planning

The draft protocol store supports multiple files and validation. The review domain controls effects. World records independently describe the possible app and its intended economics.

### ontology

The source store owns capability slugs and fulfillment claims. The snapshot importer creates independent placements in an Atlas world.

## Non-Domains

URL state, map layout, caches, generated RPC glue and application preferences are implementation details. Do not turn a view name into a second writer.

## Cross-References

[Architecture](ARCHITECTURE.md) · [Data](DATA.md) · [Implementation boundaries](../internal/SEAMS.md)
