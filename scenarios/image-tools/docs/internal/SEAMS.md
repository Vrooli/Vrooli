# Test boundaries

## Current seams

| Boundary | Substitute for fast tests | Integration proof |
|---|---|---|
| Access | Verified identity fixtures for local, tunnel and shared modes | A second owner cannot see a first owner's data. Guests cannot load private bytes. |
| Store | Isolated catalogs and roots via the shared database and storage owners | Interrupt an import and restore from backup on an empty installation. |
| Inputs | Controlled byte streams, a local source and deterministic dates | Thumbnail, details and original belong to the same revision. |
| Tool execution | Temporary tool declarations and test providers | Generate a tool, call it through CLI and typed RPC and verify its output. |
| Safety | Frozen facts, agreements, classifier outcomes and license terms | A delivered file has a decision. A refused result has no ordinary download path. |
| Runtime | Fake capacity and runners, deterministic cancellations | Recovery resumes pending children, preserves pinned outputs and reports measured work. |
| Commerce | Isolated shop, test keys, offline license files | A second installation accepts a purchase, consumes the signed refund and rejects replay of the old receipt. |

## Wire contracts and workflow transitions

Use the owning proto or HTTP decoder to test a boundary. The catalog declares available operations. The revision graph records what ran and whether dependencies changed. The queue owns child state. A component may show a pending step while these owners work. Reload it to establish what persisted.

UI tests use `renderWithProviders` and exercise real router, query invalidation, forms and decoders against explicit responses. The [browser harness](../../api/browser_test.go) exercises the compiled server, browser and storage together. An invented preview or provider response cannot qualify model quality.

## Adding a new seam

Introduce an interface where time, identity, I/O or a real execution dependency crosses an ownership boundary. Keep it as narrow as its consumer. Add a case that fails if the boundary is bypassed. See [Testing](TESTING.md) and [composition](../concepts/COMPOSITION.md).
