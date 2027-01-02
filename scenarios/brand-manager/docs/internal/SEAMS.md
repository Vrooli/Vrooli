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
| Second review | Pass a text generator to `fixtureWithReviewer` | HTTP decoding, timeout handling, proposal fingerprint, snapshot access and approval gate |
| Drawing | Inject the Image Tools URL resolver and HTTP client | Multipart submission, matching job identity, wait, decoding and partial results |
| Candidate selection | Temporary SQLite database with a failing history insert | Candidate promotion, replacement of the prior selection, brand update, snapshot and rollback |
| Alerts and voice | Pass a sender or writer into the handler | Opt-in, aggregate payloads, response shape and deadline classification |
| Shared guides | Inject the storage root and clock | PNG validation, expiry and the read-only page |
| Connect services | Repository, clock and provider interfaces | Validation, mapping and result semantics |

## Candidate lifecycle

`internal/candidates/explore.go` resolves the target before accepting generation work. Use a controlled backend and a virtual clock to separate cancellation before submission from a disconnect after acceptance. The latter must preserve completed images. `references.go` selects style inputs and builds the prompt. `refinement.go` derives children and selects the final vector.

The candidate store owns the selection transaction. It passes that transaction to the brand writer in `internal/brands/picked_mark.go`. The writer stores the asset reference and corresponding history. The integration test in `api/picked_mark_test.go` forces the history write to fail, then retries the same selection twice. A derived image can remain available for another attempt if selection fails.

## Adding a new seam

Introduce a boundary where independent inputs or side effects need control. Prefer an existing domain interface or a concrete temporary directory. Verify observable files, pixels or returned values after an operation.

## Architecture Alignment Notes

The Go composition root owns server wiring. The catalog provides the same evidence to the UI and the Test Genie adapter. The workspace persists editor documents and keeps Connect lookups current.

## UI-side seams

The browser loads shared image code in `ui/src/main.ts`. The private editor instance receives its client, navigation and save queue at startup. The Node workflow tests load selected features through the production source reader. Defer a request or image load to exercise a specific ordering without sleeping. A real browser is needed for canvas rendering, mobile input, graphics fallback and proxy-mounted URLs.

## What is NOT a seam

Avoid replacing a classifier, image transform or delivery function with a mock in the test that is intended to verify its output. A successful response alone cannot establish that a mark is visible.

## API contract manifest

`.vrooli/endpoints.json` describes registered endpoint metadata. Check `api/main.go` and the route owners for directly mounted workspace, catalog, delivery, intake and binary handlers. Keep endpoint definitions and generated artifacts aligned when changing registered contracts.

## Cross-references

[Domains](../concepts/DOMAINS.md) · [Testing](TESTING.md) · [Error handling](ERROR-HANDLING.md)
