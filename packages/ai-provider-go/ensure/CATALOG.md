# Catalog observation contract

Ensure resolves roles and their fallback models from the owner's checked-in
policy. Live catalogs provide best-effort evidence for each endpoint. A
catalog check cannot change role selection or reject a valid configuration.

| Evidence for a requested model | Observation |
| --- | --- |
| Any source yields a valid matching ID | Present |
| At least one source was queried, all lists are complete and valid, and no source yielded the ID | Absent |
| Otherwise | Unknown |

A successful fetch attests completeness with a non-nil ID slice. An allocated
empty slice represents a complete empty catalog. A missing list, fetch error,
or blank ID prevents absence. A fetch can return decoded positive evidence
alongside an error. The adapter attests that those IDs are usable. A missing
result key represents unknown, and the returned error explains degradation.

OpenRouter selects the chat or image catalog by endpoint. The generic hosted
resource adapter uses the OpenAI-compatible models catalog. Each keeps its
envelope and transport rules. The shared observer owns the evidence rule
across sources for one endpoint. An adapter that supplies a valid-looking
list without signaling incompleteness cannot be detected by this observer.

From the provider module, run `go test ./ensure -run TestCatalogObservationModel`.
The executable contract in `catalog_model_test.go` checks all 1,111 ordered
traces of zero to three responses from ten representative source outcomes.
It compares an independent per-model expectation to the production
`ObserveCatalog` call and checks that all sources are fetched. The adopter
tests exercise HTTP decoding and ensure's report with local fixtures.
