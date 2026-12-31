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

A new draft starts at version zero. Fetch the saved document before editing it. Keep the current version for draft changes and increment once to approve. Include `approvedIcon` and, when available, `approvedDark` for delivery. When second review is enabled, review the exact proposed version before submitting the approval. HTTP 409 can indicate a version conflict or a missing review.

### Concurrent edits

Use the bare hash in `revisions[id]` for a brand or `revisions["$settings"]` for settings. Send that value in double quotes as `If-Match` on PUT or DELETE. The single-brand GET and successful writes return an already quoted `ETag` for the next edit. Keep the archive response tag if an undo may follow.

Use `If-None-Match: *` to create a new record only when the identifier is unused. A stale tag or occupied identifier returns HTTP 412 before changing the submitted record. Preserve the local changes, fetch the current record and merge. Approval numbers track versions independently of draft revisions.

### App discovery and delivery

| Method and path | Behavior |
|---|---|
| GET `/catalog` | Discover scenarios with service manifests and inspect deployed identity |
| GET `/catalog/{scenario}` | Inspect a single app. Answers use `icon`, `tab`, `name`, `link` and `ver`. |
| GET `/catalog/{scenario}/icon` or `/catalog/{scenario}/tab` | Selected app icon or browser tab image |
| POST `/catalog/{scenario}/fix` | Supply `rules` and `apply`. The default preview returns candidates and messages. Applying also returns the inspected app. |
| POST `/delivery` | Preview, apply or detach. A receipt identifies the scenario, brand, version and affected files. |

For a preview, use an existing scenario, brand and approval number. A migrated approval without an embedded PNG needs rendered artwork from the client.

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

## Notes (CRUD reference)

The editor uses full document replacement. Preserve fields you do not edit. Requests without revision headers retain unconditional replacement behavior for existing integrations. A document archive and a deployed app detach are independent actions.

Typed services are mounted at root-level Connect paths. The [endpoint manifest](../../.vrooli/endpoints.json) lists registered operations for identities, assignments, assets, generation, apply, discovery and design. Inspect `api/main.go` for additional mounts. The branding phase exposes `ValidateScenario`, `PreviewFix` and `ApplyFix` through `ScenarioValidationService`.

## Adding a new endpoint

For a typed service, update its protobuf contract, handler module and API registry together. For directly mounted routes, test the path, accepted document shape, failure status and side effects against the owning handler. Update the [CLI reference](cli-commands.md) when commands change.

## Cross-references

[Configuration](configuration.md) · [Flows](../concepts/FLOWS.md) · [Errors](../internal/ERROR-HANDLING.md)
