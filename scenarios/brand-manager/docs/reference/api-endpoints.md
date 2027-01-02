# Brand Manager API

## System

Use the scenario API origin or resolve requests relative to the mounted UI path. `GET /health` reports service readiness. The paths below are relative to `/api/v1`. Send JSON except for explicit binary downloads and archive uploads.

### Library and approvals

| Method and path | Behavior |
|---|---|
| GET `/workspace` | Active `brands`, `settings`, `studies` import totals and a `revisions` map |
| GET `/workspace/brands/{id}` | Current saved editor document |
| PUT `/workspace/brands/{id}` | Save a complete document, up to 64 MiB. Match the path ID, include a name and use integer `ver`. |
| POST `/workspace/brands/{id}/review` | Submit the proposed approval for a local text review. The receipt covers the submitted identity and artwork references. |
| DELETE `/workspace/brands/{id}` | Archive the working record while preserving approvals |
| GET `/workspace/brands/{id}/versions/{n}` | Retrieve an immutable positive-numbered approval |
| GET `/workspace/assets/{id}` | Original image bytes for a managed asset UUID |
| GET `/workspace/drawing` | Current monthly drawing allowance and usage |
| PUT `/workspace/settings` | Replace the settings object, including any release policy changes |

A new draft starts at version zero. Fetch the saved document before editing it. Keep the current version for draft changes and increment once to approve. Include `approvedIcon` and, when available, `approvedDark` for delivery. When second review is enabled, review the exact proposed version before submitting the approval.

Workspace errors return a stable `code`, a client-safe `message` and a matching `error` for older clients. Branch on `code` when an HTTP status has more than one recovery action.

| HTTP | Code | Next action |
|---|---|---|
| 400 | `invalid_identifier`, `invalid_document` | Correct the field in the message. Submit a single JSON object. |
| 403 | `permission_denied` | Check caller permissions and routed test mode. |
| 404 | `not_found` | Refresh the record list and check the requested ID or version. |
| 409 | `version_conflict` | Preserve local edits and reload the latest approval. |
| 409 | `review_required` | Request a review of the exact proposal before approving. |
| 412 | `revision_conflict` | Merge local edits into the latest record as described below. |
| 413 | `payload_too_large` | Keep the document within 64 MiB. For a review, also keep the generated text brief within 24,000 bytes. |
| 500 | `save_unconfirmed` | A pending save may have published the version. Keep a copy and check the saved record before retrying. |
| 500 | `workspace_error` | Preserve edits. Check library storage and reload the committed record before retrying. |
| 503, 504 | `review_unavailable`, `review_timeout` | Check the local Ollama model and request another review. A failed review cannot authorize approval. |

### Concurrent edits

Use the bare hash in `revisions[id]` for a brand or `revisions["$settings"]` for settings. Send that value in double quotes as `If-Match` on PUT or DELETE. The single-brand GET and successful writes return an already quoted `ETag` for the next edit. Keep the archive response tag if an undo may follow.

Use `If-None-Match: *` to create a new record only when the identifier is unused. A stale tag or occupied identifier returns HTTP 412 before changing the submitted record. Preserve the local changes, fetch the current record and merge. Approval numbers track versions independently of draft revisions.

### App discovery and delivery

| Method and path | Behavior |
|---|---|
| GET `/catalog` | Inspect deployed identity. A failed inspection returns a row with an `unavailable` reason and empty answers. |
| GET `/catalog/{scenario}` | Inspect a single app. Answers use `icon`, `tab`, `name`, `link` and `ver`. |
| GET `/catalog/{scenario}/{image}` | Local artwork selected by the catalog. Follow its `icon`, `tabIcon`, `tabVariants.light`, `tabVariants.dark` and `linkPreview.image` paths. |
| POST `/catalog/{scenario}/fix` | Preview with `rules`. Review the candidates and send their `revision` with the same rules and `apply: true`. HTTP 409 with `preview_changed` requires a new review. |
| POST `/delivery` | Preview, apply or detach. A receipt identifies the scenario, brand, version and affected files. |

Each answer has a message in `t`. Its `k` is empty for a pass, `w` for an advisory, `b` for a blocker and `q` for a skipped check. Findings identify the relevant file in `path`. Only `fixable` findings support automatic metadata repair. A true `verifiedLock` means the files match the pinned release. The `ver` answer separately compares that release with the latest available approval.

A local image may be available for a proposed repair even if the app does not reference it. Display it as installed only when `linkPreview.linked` is true. Remote preview images require visual inspection. Automatic check reports from `GET /checks/latest` list failed inspections in `unavailable` separately from `results` and `blockers`.

For a delivery preview, use an existing scenario, brand and approval number. A migrated approval without an embedded PNG needs a new approval with artwork before installation. Caller-supplied draft artwork can be previewed but cannot replace missing approved artwork.

```json
{"scenario":"target-app","brand":"saved-brand","version":1,"preview":true}
```

Inspect the preview before any write. Omitting `preview` selects the write path. To detach an existing association include `detach: true` and the linked brand. Delivery accepts requests up to 32 MiB.

### Intake and storage

| Method and path | Behavior |
|---|---|
| POST `/intake/site` | Supply `url` for website metadata and an optional icon |
| POST `/intake/name` | Supply `name` and selected `us`, `web` and `store` checks. Returns leads for review. |
| GET `/intake/storage` | Workspace path, bytes and folder sizes |
| GET `/intake/library.zip` | Download the portable library archive |
| GET or POST `/intake/backups` | Inspect saved copies and pending operations, or create a manual backup |
| POST `/intake/storage` | Queue a confirmed move or restore for startup. A restore upload uses `application/zip` with `X-Confirm-Restore: true`. |
| DELETE `/intake/storage` | Cancel a pending operation before activation |

### Suggestions, sharing and notifications

| Method and path | Behavior |
|---|---|
| POST `/ideas/voice` | Request a local writing suggestion from `name`, `line` and `story` |
| POST `/guides` | Store a read-only snapshot with title, text and optional PNG |
| GET `/guides/{id}` | Read a shared guide during its 30-day lifetime |
| POST `/alerts` | Request a notification subject to workspace preferences |
| GET `/brand-manager/candidates/thumbnail?id={id}` | Candidate image bytes |
| GET `/brand-manager/brands/mark?brand_id={id}` | Brand artwork with optional version query |

### Delegated access

A request awaiting operator review returns HTTP 428 with `X-Brand-Review-ID` and `X-Brand-Review-Deadline`. Resubmit the same operation after approval. The decision covers the verified run, input and action-affecting headers. Writes are consumed once, even on handler failure. Read decisions last for the original ten-minute window. Restarting discards the in-memory inbox. Connect callers receive standard RPC codes.

### Service failures

A guide accepts one JSON object up to 8 MiB, including text and an optional PNG up to 2048 pixels per side. Missing and expired links return 404. Unreadable stored snapshots return 503. Voice requests distinguish an empty suggestion (502), model unavailability (503) and timeout (504). An alert timeout leaves delivery unconfirmed. Check the inbox before retrying.

## Notes (CRUD reference)

The editor uses full document replacement. Preserve fields you do not edit. Requests without revision headers retain unconditional replacement behavior for existing integrations. A document archive and a deployed app detach are independent actions.

Typed services are mounted at root-level Connect paths. The [endpoint manifest](../../.vrooli/endpoints.json) lists registered operations for identities, assignments, assets, generation, apply, discovery and design. Inspect `api/main.go` for additional mounts. The branding phase exposes `ValidateScenario`, `PreviewFix` and `ApplyFix` through `ScenarioValidationService`.

Connect `UpdateBrand` checks the version and update time again when it writes. A newer draft can share the same approval number. After a failed precondition, fetch the current brand, merge the intended changes, and resubmit with the new `expected_version`. A candidate style reference resolves first by exact ID, then by case-insensitive slug, then by case-insensitive name across the library. Supply an ID if the winning slug or name matches several brands.

## Adding a new endpoint

For a typed service, update its protobuf contract, handler module and API registry together. For directly mounted routes, test the path, accepted document shape, failure status and side effects against the owning handler. Update the [CLI reference](cli-commands.md) when commands change.

## Cross-references

[Configuration](configuration.md) · [Flows](../concepts/FLOWS.md) · [Errors](../internal/ERROR-HANDLING.md)
