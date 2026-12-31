# Boundaries for implementation and tests

## Wire contracts live in proto, not seams

The Connect services use the protobuf contracts in `packages/proto`. Manual HTTP routes are described in the [API reference](../reference/api-endpoints.md). Test the request and response shape at the handler boundary.

## Workflow transitions are not seams

A draft, approval or installed identity is a state. Exercise the real transition against a controlled workspace or scenario fixture. See [Flows](../concepts/FLOWS.md).

## Current seams

| Boundary | Substitute in a test | Behavior to keep real |
|---|---|---|
| Workspace | Temporary root and SQLite index | File publication, version checks and restart recovery |
| Catalog | Local scenario tree and release policy | Page parsing, icon classification and lock comparison |
| Delivery | Disposable target and generated PNG | Preview, staged writes, receipt and hashes |
| Website intake | Fixture HTML and bounded network test cases | Metadata extraction and public address restrictions |
| Second review | Text generator implementing the reviewer interface | Proposal fingerprint and approval gate |
| Connect services | Repository, clock and provider interfaces | Validation, mapping and result semantics |

## Adding a new seam

Introduce a boundary where independent inputs or side effects need control. Prefer an existing domain interface or a concrete temporary directory. Verify observable files, pixels or returned values after an operation.

## Architecture Alignment Notes

The Go composition root owns server wiring. The catalog provides the same evidence to the UI and the Test Genie adapter. The workspace persists editor documents and keeps Connect lookups current.

## UI-side seams

The browser loads shared image code in `ui/src/main.ts`. The Manual scripts use a relative API client and a queue of document saves. The Node workflow tests isolate action behavior. A real browser is needed for canvas rendering, mobile input, graphics fallback and proxy-mounted URLs.

## What is NOT a seam

Avoid replacing a classifier, image transform or delivery function with a mock in the test that is intended to verify its output. A successful response alone cannot establish that a mark is visible.

## API contract manifest

`.vrooli/endpoints.json` describes registered endpoint metadata. Check `api/main.go` and the route owners for directly mounted workspace, catalog, delivery, intake and binary handlers. Keep endpoint definitions and generated artifacts aligned when changing registered contracts.

## Cross-references

[Domains](../concepts/DOMAINS.md) · [Testing](TESTING.md) · [Error handling](ERROR-HANDLING.md)
