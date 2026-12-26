# Runbook — Channel Manager

This document records operator procedures for running, diagnosing,
recovering, and maintaining the scenario.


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

## The daily loop

At P0 every action is executed by hand, so the operator *is* the executor. This is
the core procedure, not a fallback. Create the identity first with its public
metadata, purpose, goals, notes, lifecycle, and environment reference; a
credential-authority reference is optional for manual work and is never a
credential value:

```bash
channel-manager channel create --id "<identity>" --platform "<platform>" --purpose "<purpose>" --environment "<environment>" --handle "<public-handle>" --label "<operator-label>" --goals "<goal-a,goal-b>" --notes "<operator-note>"
channel-manager channel overview
channel-manager channel complete "<action-id>" --evidence "<url-or-note>"
channel-manager channel observe "<identity>" --value 1240
channel-manager channel timeline "<identity>"
```

Two habits matter more than the commands. **Complete actions inside their window** —
the window is the point, and an action executed hours late is a different
behavioural signature from the one the program declared. And **record a metric
observation whenever the platform shows you one**, even casually; a baseline is only
as regular as the operator, and nothing downstream works without it.

## Live browser-execution acceptance (operator-gated)

Browser dispatch is available for synthetic validation, but it is **not** approved
for a real platform by default. Do not dispatch a live action until every preflight
item below has been completed by the accountable operator:

- Add a dated per-platform, per-action-kind acceptance row to
  [`../internal/DECISIONS.md`](../internal/DECISIONS.md) § D-009. The row must name
  the operator and state the accepted platform-terms exposure; a generic approval
  is not enough.
- Use a dedicated sanctioned test identity, never a production identity. Confirm
  its environment attestation and its credential-authority reference without printing a credential.
- Use an authenticated human session or the local owner CLI. Both services need their private listeners on the same installation.
- Create one browser session profile for that identity only and choose one declared
  profile key from `.vrooli/device-control/consumer-declaration.json`.
  Record the opaque browser profile ID and an operator-reviewed persisted browser workflow
  UUID only in Channel Manager's runtime assignment. Do not reuse either reference
  for another identity. The declaration is scenario-owned configuration, while Device Control
  keeps the protected browser state in its own encrypted store.
- Verify that the operator has the scoped credential-authority access required by the approved Device Control
  workflow. The workflow receives the queue ID as `ACTION_ID`. Channel Manager stores only the authority reference. Keep credentials, cookies and session contents out of its database, API responses and logs.
- Queue one non-destructive, platform-approved test action through the normal
  Channel Manager release path. Capture its action ID, browser execution ID, timestamps,
  outcome URL or platform-post ID, and any artifacts in the action evidence. The
  execution-review endpoint returns only Device Control status and stable artifact identifiers. Independently verify the platform result before marking the action complete.

If dispatch, the workflow, or the authority read fails, leave the action uncompleted and
use the permanent manual executor. If a live action succeeds unexpectedly or its
account/environment becomes suspect, pause the identity immediately; quarantine it
when the warming gate requires that terminal outcome. Record the incident and the
action/Device Control IDs in [`../internal/PROBLEMS.md`](../internal/PROBLEMS.md), preserve the
evidence, and do not retry browser execution until the accountable operator records
a new decision. A live acceptance is complete only when the release receipt and any
first-comment outcome are reconciled in Content Desk and the relevant requirement
evidence is updated truthfully.

## Common Incidents

| Symptom | Checks | Fix | Escalation |
|---|---|---|---|
| Scenario does not start | `make status`, `make logs` | `make restart`, then inspect lifecycle logs | Record recurring failures in `../internal/PROBLEMS.md`. |
| API unhealthy | `/health`, SQLite path, API logs | Run `make setup`, verify writable data dir | Check `INTEGRATIONS.md` for dependency expectations. |
| UI blank or stale | UI port, browser console, `ui/dist` freshness | `make setup` then `make restart` | Add troubleshooting entry if recurring. |
| CLI talks to old API | `channel-manager status`, configured API base | Reinstall via `make setup` | Update CLI reference if command changed. |
| An identity's queue is empty and it is mid-program | `channel-manager channel overview` — inspect its program, queue, and flag state. | A waiting gate is normal until its interval elapses. A pause needs a flag resolution. | A gate stalled well past its interval is a defect; file it. |
| An action cannot be queued | Read the refusal reason — it names phase, ceiling, or eligibility. | Refusals are correct behaviour, not errors. A phase-forbidden action means the program is not ready for it. | If a *valid* action is refused, the descriptor or the ceiling is wrong. |
| Identity flagged and paused | `channel-manager channel overview` and `channel-manager channel timeline "<identity>"` for the evidence that raised it | **Operator decision. Never auto-resume.** Judge the measurement against the baseline; resolve or keep paused. | If flags fire constantly on healthy accounts, the decay thresholds are too tight — record it against the platform descriptor. |
| Identity quarantined | The gate measurement that failed | **Do not resume.** Quarantine means abandon and rebuild with a tighter environment (D-007). | Repeated quarantines on one environment are evidence the attestation was wrong. |
| Credential authority unreachable | Control-plane credential authority health | Browser and API execution fail terminally; manual execution is unaffected. | No action is ever marked complete on a credential failure. |
| Descriptor edit not taking effect | Confirm the lifecycle was restarted against the intended immutable descriptor directory. | Stop, inspect the descriptor JSON, and restart through `make restart`; descriptors are read and validated at boot. | A descriptor validation failure blocks startup loudly; read the error. |

## Backup / Restore

Local SQLite. What matters is which parts are reconstructable, because the answer
is "almost none of them."

| Data | Backup Procedure | Restore Procedure | Status |
|---|---|---|---|
| SQLite database | Include the scenario data dir in the machine's normal backup. | Restore the file with the scenario stopped. | **Irreplaceable.** Action records, release records, metric observations, and program observations are the only record of what was done as real accounts, and no second copy exists anywhere (`DATA.md` § Rebuild contract). |
| Descriptors under `data/` | Versioned in git. | Restore the files, then restart the lifecycle so boot-time validation reloads them. | Fully recoverable. |
| Baselines | None needed. | Recomputed from observations. | Rebuildable cache. |
| Credentials | **Not here.** The credential authority owns them and has its own recovery-bundle story. | n/a | Backing up this database never backs up a credential — by design. |

A restored database that has drifted behind the live accounts is worse than no
restore: the queue will reschedule actions that were already performed, and cadence
accounting will under-count. After any restore, reconcile the day's completed
actions before resuming the queue.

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

## PP9 release lifecycle projection

Channel Manager exposes durable release admissions, reported provider-held or
provider-scheduled state, and outcome receipts through `GET
/api/v1/channel-manager/provider-releases`. The projection reports local-ledger
observation and deterministic revisions; it does not read provider state.
The handler reads Channel Manager's local release ledger and does not call
Portfolio or Personal Planner.
Local queue status remains separate from provider state. The owner record keeps
the provider schedule reference and reported instant; the consumer view exposes
the instant but omits the reference. Provider freshness is unknown, and the source does not support withdrawal
tombstones. Do not use an empty projection or a missing receipt to conclude
that a provider queue is empty or a release was withdrawn. New typed release
admissions require the exact approved draft revision. This read route requires a verified principal with
`channel-manager:read`; this runbook does not establish a production caller,
grant, or cross-scenario authorization. See the [PP9 cross-owner
map](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/OWNER-MAP.md)
and [G5 projection receipt](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/CHANNEL-MANAGER-G5-20261210.md)
for the implemented read boundary and unresolved limits.

### Inspect and recover a projection read

Use a verified owner client with `channel-manager:read`:

```text
GET /api/v1/channel-manager/provider-releases
```

Record `source_revision`, `observed_at`, `freshness`, `provider_freshness`,
`completeness`, and the returned release IDs/revisions. The snapshot revision
is deterministic over the projected release items; the observation time
only means the Channel Manager ledger was read. It is not a provider check.
The projection includes queued admissions and completed receipts. It identifies
legacy receipts without an approved draft revision or provider-state report as
incomplete; do not infer missing data from current drafts or platform state.

This route is the approved `internal_project_metadata` view for callers that
already hold `channel-manager:read`; it does not grant a principal, capability,
or operation. Its field allowlist is: snapshot contract/version/source/source
revision; observed time, freshness, provider freshness, completeness and notes;
tombstones and support flag; and for each release ID/revision, draft ID and
revision/binding, local status, provider state, provider scheduled and observed
times, completion time, outcome source, and evidence reference. `provider_reference`
is deliberately omitted here and remains only in the durable owner receipt.

Each projected release has a stable item `revision`, `draft_id`, exact
`draft_revision_id` when known, local `status`, `provider_state`, optional
provider schedule time and observation time, and `outcome_source`.
`evidence_reference` is emitted only as the exact opaque locator
`channel-manager:release-receipt/<release-id>`; it is not dereference authority.
`provider_state` is `provider_held`,
`provider_scheduled`, or `unknown_not_reported`; these observations never
change the local action's queue status. `outcome_source` is
`manual_owner_report`, `verified_provider_receipt`, or an explicit unknown for
legacy data. The top-level `source_revision` covers the sorted projected items.
Repeat reads are safe and have no write side effect.

Owner synthetic checks:

```bash
cd scenarios/channel-manager/api
go test ./internal/channelmanager -run 'Test(RevisionBoundProvider|ProviderReleaseSnapshot|StoreRoundTrip)' -count=1
go test ./handlers/channelmanager -run 'Test(ProviderReleaseSnapshot|EligibilityAndRelease|SubmitReleaseFailsClosed)' -count=1
```

If the route is unavailable, check `make status` and `make logs`, then follow
this RUNBOOK's service recovery and backup/restore steps. Restore the local
database only with the scenario stopped. Before resuming queued work after a
restore, reconcile completed actions against the live accounts as this RUNBOOK
requires. Then repeat the GET and compare the returned source/release
revisions. A read retry is safe to repeat; it does not queue or dispatch an
action. The projection has no local last-good cache or outage status separate
from route availability.

### Correction, replay, withdrawal, and rollback limits

This projection is read-only. It has no downstream-reader registration,
correction, withdrawal, conflict-resolution, replay-write, rollback, or
provider-refresh operation. Its deterministic revision supports comparing
repeated reads; it does not make provider state replayable. Queued action
records are not exposed as provider-scheduled state, and missing receipts do
not establish absence or withdrawal. A completed receipt's current source
fields do not provide an approved draft revision for correction. Do not change
a receipt or retry a provider action to repair a projection discrepancy. Route
any outcome dispute through the existing Channel Manager owner procedure and
accountable operator;
live browser/provider execution remains subject to the acceptance gate above.
The source's lack of withdrawal/tombstone support and exact draft-revision
binding remain unresolved owner capabilities.
No existing Portfolio publication row is mapped to a release by this route;
the Marketing and Presence manager's row classification and source-owner
acceptance remain open.
