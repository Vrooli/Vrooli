# Provider-description fleet stage

Search Hub's provider registry is the source owner for its description-routing
vectors. `internal/experimentarms.ProviderDescriptionFleetSource` snapshots
the routing-profile projection from `internal/registry`, embeds the segments returned by
`internal/routing.ProviderDescriptionSegments`, and reads
durable update/tombstone rows produced by the provider registry triggers.
Snapshots are bound to the namespace-injected arm registry and the source
profile digest is verified before replay.

The production route is
`POST /v1/embedding-experiments/arms/{armID}/generation`. It uses the immutable
recipe stored on the arm and an arm/recipe deterministic source snapshot. It
does not accept request-provided recipe, source, collection, snapshot, or peak
bytes. It requires the lifecycle to compose:

1. `FleetDescriptionEncoder`, with a complete verified recipe matching the
   arm's immutable recipe;
2. `FleetStagePeakEstimator`, derived from the source point count and recipe;
3. `aisearch.FleetAdmissionGate`, which produces fresh exact-operation
   admission consumed by the shared Qdrant fleet adapter.

## Startup and query behavior

`api/main.go` resolves the trusted Ollama encoder, constructs the provider
point-count peak estimator and initializes a disk job admission gate through
the capacity broker. An authorized stage request returns 503 when a dependency
is unavailable. Promotion, rollback and deletion require an independent human.

The v6 fleet recipe stores the SHA-256 digest of each segment's text alongside
its source, provider and recipe IDs. The snapshot and registry change feed use
the same normalized profile fields. Query ranking takes the best finite score
for each eligible provider among segments that still exist in its current
profile. Removed segments, mismatched recipes and points missing a digest
cannot contribute. If every returned point fails this check, the router records
`fleet_semantic_no_current_evidence` and uses the lexical results.

Older generations need a new admitted build under the v6 recipe before their
content can supply this evidence. Keep the previous arm available for the
previous build until rollback has been verified.

Staging does not enable steady-state routing. Startup still supplies no
semantic operation admission, semantic peak estimator or verified request
identity resolver. The router therefore retains lexical selection. The
generation gate cannot authorize query, upsert or delete operations.

Run `go test -race ./internal/experimentarms ./handlers/routing ./internal/routing`
from the API directory to exercise snapshot replay, changed descriptions,
fallback, and missing dependencies. These checks use local fixtures and
provide no evidence of a live cutover or storage reclamation.
