# Channel Manager API

## System

Use `GET /health` to check API readiness. For registered operations consult [endpoint metadata](../../.vrooli/endpoints.json). The [router](../../api/handlers/channelmanager/module.go) also mounts account operations used by the CLI. Resolve the base through Vrooli and preserve the caller’s verified identity.

## Campaign operations

Paths in this table are relative to `/api/v1`. JSON requests must use the appropriate content type. Use synthetic observations in an isolated test workspace.

| Method and path | Contract |
| --- | --- |
| GET `/workspace` | Returns `{revision,state}`. Revision zero with null state is a new workspace. |
| PUT `/workspace` | Send the last read revision and the complete state. Use the returned revision for the next write. Over 8 MiB returns 413. A stale revision returns 409. Policy validation failures return 422. |
| GET `/content-drafts` | Browse Content Desk drafts. Supply `id` to read a selected draft. |
| GET `/released-asset` | Search released media with `q` or resolve one release with `id`. |
| GET `/results` | Returns `through` and daily observations for a seven-day UTC window. |
| POST `/results` | Record one result event. Creation returns 201, matching replay 200 and conflicting reuse 409. |
| POST `/assistance/task` | Save an Agent Manager task for review. Use `kind` of `reply` or `followup`, the post and the comment for a reply. |
| POST `/assistance/reading` | Preview an existing Device Control reading for review. |
| GET `/settings/integration` | Resolve a supported service by display `name` and check readiness. |
| GET or PUT `/settings/alerts` | Read scoped Notification Hub preferences or update one category. |
| GET `/settings/billing` | Read memberships. Supply `account` for selected-account usage or add `receipt` for a reservation belonging to that payer. |
| POST `/settings/signin` | Send `action` of `begin`, then `check` or `cancel` with the returned user `code`. The device secret stays in server memory. |
| POST `/settings/analysis` | Preview a failed Device Control run, approve a bounded diagnosis or check an interrupted request. |

## Device Control review

Use a verified operator session. Test-mode workspaces cannot access live account services. The [owner contract](../../api/handlers/settings/analysis.go) accepts three actions.

- `preview` takes a failed `execution_id`, an issue category and `locale` of `en`. It returns six facts, an evidence fingerprint, output bound and each eligible route’s provider cost ceiling in USD micros.
- `run` requires those same inputs, the returned `fingerprint`, one stable UUID `operation_id`, explicit `approved: true` and the chosen `source` and `max_cost_micros`. Local review requires a zero ceiling. Credit review also requires `expected_payer`, checked against the linked issuer’s actual default owner account. Device Control rechecks evidence and payer at dispatch. Changing any reviewed term requires fresh approval.
- `receipt` reads the original paid request using the same terms and operation ID. It cannot create a grant, reservation or model request. If the outcome remains unknown, keep the original ID for reconciliation. Never submit a replacement operation until the owner confirms the original outcome.

## Result evidence

See the [receipt import contract](results.md) for accepted event types, timestamp rules, attribution fields and examples.

## Account operations

Use [ChannelManagerService](../../../../packages/proto/schemas/channel-manager/v1/channelmanager/channel_manager.proto) for cross-scenario reads, eligibility, revision-bound release admission, outcome and metric delivery, automation assignment and browser review. Use `GetEligibility` for a single action and route. The owner binds a managed publisher through `ActivateIdentity`. A workspace uses `PrepareWorkspaceRelease` and `AdmitWorkspaceRelease`. Content Desk calls `SubmitReleaseV2` with its decision, revision and digest. The obsolete submission operation refuses all work. A workspace save cannot manufacture a release.

For an uncertain admission use `GetRelease` with the original key. If replaying an admission, keep every field identical. `BeginRelease` persists the attempt before any handoff. `CancelRelease` applies only to an unstarted reservation. `ReportPublication` records owner evidence. `ReconcileRelease` only reads provider evidence and requires a qualified adapter. `DeliverReleaseOutcome` forwards one pending observation to Content Desk. `RecoverBrowserAction` recovers a Device Control execution without dispatch. For a filtered view of provider facts see [GET /api/v1/channel-manager/provider-releases](../operations/RUNBOOK.md#pp9-release-lifecycle-projection).

## Adding a new endpoint

Declare the operation in its owning module. Update the generated client contract for RPCs and document CLI bindings or omissions. Run `make endpoints` and test both success and refusal through the mounted handler.

## Cross-references

[CLI](cli-commands.md) · [Configuration](configuration.md) · [Verification](../internal/TESTING.md)
