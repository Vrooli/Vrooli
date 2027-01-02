# Atlas service reference

## System

The lifecycle returns a UI origin and an API origin. Check `GET /health` on the latter. It reports service readiness, independent of market evidence and inventory completeness. The [endpoint manifest](../../.vrooli/endpoints.json) is the operation list. The [protobuf directory](../../../../packages/proto/schemas/tech-tree-designer/v1/) defines request and response fields.

Connect paths have the form `/vrooli.tech_tree_designer.v1.<domain>.<Service>/<Method>`. Use the generated client or HTTP POST with the Connect protocol header and a JSON object. For a read-only local check run

```sh
origin="http://localhost:$(vrooli scenario port tech-tree-designer api)"
curl --fail-with-body -H 'Content-Type: application/json' -H 'Connect-Protocol-Version: 1' \
  --data '{"worldId":"learning","kind":"tile","parent":"","limit":20}' \
  "$origin/vrooli.tech_tree_designer.v1.atlas.AtlasService/LoadWorld"
```

| Domain and service | Methods and boundary |
|---|---|
| atlas.AtlasService | ListWorlds, CreateWorld, LoadWorld, CommitWorld and ListHistory. Pin all subsequent pages to the first response. Preserve an explicit empty parent to request root tiles. |
| graph.GraphService | ListSystems provides the inventory. DescribeTechTree, GetNeighborhood, FindPath, ListAncestors and ExportTechTree query the interface graph. Inspect warnings and extraction coverage. |
| assessment.AssessmentService | AssessRelease accepts a world, revision and target for a declared case. An empty request replays the recorded handoff experiment. Inspect exclusions, evidence age, named readers and coverage with the result. |
| review.ReviewService | ListProposals, GetProposal, ReadContent, ReviseProposal, ReviewSelection and ApplySelection. Reconcile the exact operation on interruption. See [review and recovery](REVIEW.md). |
| planning.PlanningService | CreatePlannedScenario, ListPlannedScenarios, GetPlannedScenario, PutPlannedProtoFile, DeletePlannedProtoFile and ValidatePlannedScenario. The compatibility MaterializePlannedScenario call refuses unpinned publication. |
| ontology.OntologyService | Read and maintain source capabilities, edges and fulfillment links. Inspect focus, coverage, both reverse lookups and the overlay. ImportTopology targets the source store. Creating an Atlas world from it copies a snapshot. |

## Planned Endpoints

Work delegation, portfolio accounting and live diagnostics belong to separate owners. They have no implicit execution route through CommitWorld. A contributed document may describe an external operation without triggering it. Add operations to the schema, service, registration, manifest and callers together.

## Cross-references

[CLI](cli-commands.md) · [Data ownership](../concepts/DATA.md) · [Connect](../guides/connect.md) · [Error handling](../internal/ERROR-HANDLING.md)
