# Brand Manager decisions

Keep product boundaries and implementation tradeoffs visible when changing the workflow.

## Decision Log

| Date | Decision | Reason and consequence |
|---|---|---|
| 2026-12-31 | Use The Manual for the complete library and editor. | One library includes standalone identities and live scenarios. The design review strip and demo brands have no role in production. |
| 2026-12-31 | Keep presentation effects separate from approved artwork. | A user can experiment with lighting, material and layer height while phone, browser and print proofs stay flat. |
| 2026-12-31 | Derive checks from installed files. | A draft cannot clear a deployed issue. The catalog and Test Genie share inspection, while the release policy controls severity. |
| 2026-12-30 | Keep working identities in a single managed location. | One brand can serve multiple apps. Delivery writes the finished files, version and hashes into each app. |
| 2026-09-15 | Separate concept exploration from vector preparation. | The Vega comparison favored illustration-first exploration. Reference images preserve family resemblance. Explicit vector directions are still useful for flat artwork. |
| 2026-06-27 | Keep authoring and brand validation in one scenario. | The Test Genie delegated phase uses the scenario's own validation service. |
| 2026-06-27 | Embed SQLite. | The Go API can maintain typed lookups and asset metadata without a separate database service. |

## Superseded Decisions

The former page-by-page editor and test-focused rules registry have been replaced by the Manual and five identity questions. The scenario-local database now serves as a migration source. Keep legacy slug and UUID resolution for previously applied identities.

## Cross-References

[Architecture](../concepts/ARCHITECTURE.md) · [Progress](PROGRESS.md) · [Problems](PROBLEMS.md)
