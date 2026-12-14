# Runbook — Content Desk

This document records operator procedures for running, diagnosing,
recovering, and maintaining the scenario.

## Status — partial

This runbook covers scenario lifecycle, troubleshooting, and PP9 work-intent
operations. SQLite and blob backup/restore procedures remain deferred.


Use this document to answer:

- How do I start, stop, and inspect the scenario?
- What checks should I run during an incident?
- How do I back up or restore state?
- Where should operational issues be recorded?

## Start / Stop / Status

Use lifecycle-managed commands from the scenario directory:

```bash
make setup
make start
make status
make logs
make stop
make test
```

Do not start API/UI binaries directly. The lifecycle owns process
naming, ports, health checks, and logs.

## Common Incidents

| Symptom | Checks | Fix | Escalation |
|---|---|---|---|
| Scenario does not start | `make status`, `make logs` | `make restart`, then inspect lifecycle logs | Record recurring failures in `../internal/PROBLEMS.md`. |
| API unhealthy | `/health`, SQLite path, API logs | Run `make setup`, verify writable data dir | Check `INTEGRATIONS.md` for dependency expectations. |
| UI blank or stale | UI port, browser console, `ui/dist` freshness | `make setup` then `make restart` | Add troubleshooting entry if recurring. |
| CLI talks to old API | `content-desk status`, configured API base | Reinstall via `make setup` | Update CLI reference if command changed. |

## Backup / Restore

The generated template uses local SQLite state. Product scenarios must
define backup and restore procedures before production deployment.

| Data | Backup Procedure | Restore Procedure | Status |
|---|---|---|---|
| SQLite database | deferred | deferred | Define before deployment. |
| Blob files | deferred | deferred | Define if binary/blob domains remain. |

## Maintenance Tasks

| Task | Frequency | Command / Procedure |
|---|---|---|
| Validate tests | before handoff | `make test` |
| Inspect logs | as needed | `make logs` |
| Regenerate endpoints | after API endpoint changes | `make endpoints` |
| Regenerate UI strings | after i18n changes | `cd ui && pnpm strings:gen` |

## Escalation

Record known operational issues in
[`../internal/PROBLEMS.md`](../internal/PROBLEMS.md). Append meaningful
completed work to [`../internal/PROGRESS.md`](../internal/PROGRESS.md).

## Cross-References

- [`DEPLOYMENT.md`](DEPLOYMENT.md) — deployment tiers and release checklist
- [`OBSERVABILITY.md`](OBSERVABILITY.md) — logs, metrics, and health signals
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — common fixes
- [`../reference/configuration.md`](../reference/configuration.md) — runtime configuration

## PP9 marketing work-intent projection

Content Desk's owner-local editorial work projection is `GET
/api/v1/marketing/work-intents`; owner changes use the revision-checked `POST
/api/v1/marketing/work-intents` route, and withdrawal is an explicit
`DELETE /api/v1/marketing/work-intents/{id}` that leaves a tombstone. Replaying
an operation with the same idempotency key returns its original result; stale
source or item revisions conflict. A partial or unavailable read must not be
treated as an empty queue. The routes do not call Portfolio or Planner.

### Inspect and recover a source read

Use an authenticated Content Desk client in the owner environment:

```text
GET /api/v1/marketing/work-intents
```

Record the returned `source_revision`, `observed_at`, `freshness`,
`completeness`, item IDs/revisions, and draft `source_revision_id`. A successful
read currently reports `fresh` and `complete`; a storage read error returns
HTTP 503. On 401/403, stop: the verified principal, capability, or exact write
operation authority is missing. On 503, inspect the scenario with `make status`
and `make logs`; after service/storage recovery, repeat the GET and compare the
source revision and item revisions before acting. There is no documented
offline projection reader or last-good snapshot in this owner route. The
existing RUNBOOK still marks the SQLite backup/restore procedure deferred, so
database restoration is not supplied by this PP9 path.

The cross-owner response uses the Marketing-approved allowlist:

- Envelope: `contract`, `version`, `source_id`, `source_revision`,
  `observed_at`, `freshness`, `completeness`, and `items`.
- Each item: `id`, `revision`, `source_revision_id`, `draft_id`,
  `semantic_type`, `status`, `tombstone`, `observed_at`, `owner_route`, and
  `completion_meaning`. `wanted_by_date` and `time_zone` are optional.

The item `observed_at` can differ from the snapshot `observed_at`. Preserve
both values. The response omits `remaining_effort_minutes`, `portfolio_ref`,
`privacy_class`, draft contents, evidence, account data, and provider data. Keep
these fields out of Portfolio and Planner projections. POST and DELETE success
responses use the same item allowlist. Do not add fields without a Marketing
owner decision. See Marketing's [owner field decision](../../../../../.vrooli/research/topics/marketing-and-presence/DECISIONS.md#owner-route-and-field-allowlist-addendum--2026-12-11).

`owner_route` is `/content?workIntentId=<stable-work-id>`. Use it to open the
specific work item in Content Desk. `completion_meaning` is the source-owned
generic completion criterion; it is not an actual outcome or evidence record.

### Correct, replay, withdraw, and resolve conflicts

To create or revise an item, first inspect the selected draft's current
revision in the Content Desk owner UI or through its existing
`ArtifactsService.GetDraftCurrentRevision` operation. Use that exact
`revision_id` in `expected_source_revision_id`, plus `draft_id`, the
caller-stable work-item `id`, `semantic_type`, and a fresh `idempotency_key`
in `POST /api/v1/marketing/work-intents`. Start a new item with
`expected_work_revision: 0`; for a correction, use the current item revision
from GET. Keep the same key and identical request body when retrying an
uncertain POST: the service returns that operation's
original revision. A key reused with different content conflicts. A changed
draft or item revision also conflicts; GET again, review the new state, and
submit a newly keyed correction only if it remains the intended owner change.

To withdraw, use `DELETE
/api/v1/marketing/work-intents/{id}?expected_revision=<current>&idempotency_key=<new-key>`.
The result is a retained tombstone and withdrawn items are terminal. There is
no restore/undelete or rollback route; do not try to recreate a withdrawn item
under its old ID. The prior revisions remain in the owner ledger. This API does
not register a Portfolio/Planner caller, map existing schedule rows, or grant
acceptance of work/time to Planner. Marketing has accepted the owner contract
and field allowlist. Production caller configuration remains open.

GET requires a verified principal with `content-desk:read`. POST and DELETE
require a verified principal with `content-desk:write` plus exact operation
authority: `content-desk.work-intent.save` or
`content-desk.work-intent.withdraw` on `content-desk:work-intent/{id}`. No
production caller identity, grant, or cross-scenario authorization is
established by this runbook. Do not infer that a feed row is an owner work
item, that a wanted-by date is an accepted Planner allocation, or that a
publication intent requests human time. No production Portfolio caller
identity, grant, or cross-scenario authorization is established. See the [PP9
cross-owner map](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/OWNER-MAP.md)
and the [G5 implementation receipt](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/MARKETING-G5-CONTENT-DESK-20261210.md)
for current contract limits and unresolved adoption work.
