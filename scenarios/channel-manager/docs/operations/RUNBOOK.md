# Channel Manager runbook

Recover a private workspace, inspect account operations and reconcile external release evidence.

## Start / Stop / Status

Use lifecycle-managed commands from the scenario directory:

```bash
make setup
make start
vrooli scenario wait channel-manager
```

Use `make status` for a snapshot, `make logs` for diagnostics and `make stop` to shut down. After each restart run `vrooli scenario wait channel-manager` once. The lifecycle owns process
naming, ports, health checks, and logs.

## The daily loop

Open Today for campaign work. Use Activity → Operator tools for the managed identities and queue. The same operations are available through the CLI. Use public metadata and an environment reference. Keep any credential value in the credential authority.

Run `channel-manager channel overview` to identify the managed account and pending action. Use [the CLI reference](../reference/cli-commands.md) for creation, completion, observations and timeline inspection. In Operator tools, record the original evidence against the selected action and confirm it appears in that identity’s timeline.

Complete an action inside its window. A late action may fall into a different cadence period. Record observations with their actual time and source so subsequent comparisons have a consistent baseline.

## Recover a release

Open the original post in Planner or **Activity → Operator tools → Releases**. In the CLI, use `channel-manager release get --release-id "$RELEASE_ID" --json`. After a lost scheduling response, use `--idempotency-key` with the original key instead. Keep the returned preview private.

| Next action | Safe response |
| --- | --- |
| `wait` | The approved handoff is still in the future. Inspect the saved zone and UTC offset. |
| `begin` | The window is open. Recheck account, source approval and media. Only a person authorized for this exact post may begin. |
| `review_new_window` | Cancel the unstarted local reservation. Choose a new time and obtain a new review. |
| `reconcile` | A handoff may already have crossed the platform boundary. Inspect the existing post, drafts, schedules and account history. Do not resubmit, switch channel or perform a second manual send. A missing result leaves the hold in place. |
| `check_report` | An operator supplied a post ID, public URL and publication time. Keep the report separate from independent verification. This installation has no live provider reader. |
| `deliver` | Deliver the next pending observation to Content Desk. Each observation has its own acknowledgement. A delivery failure leaves the public fact intact. |
| `inspect_legacy` | Preserve the original record. It lacks the new approval and attempt binding. Reconcile it with its source before making any new plan. |

The operator can report an existing manual publication against its original attempt. Enter the actual publication time in UTC. For a requested first comment, record its result and evidence separately. A failed comment leaves a partial result. Never repeat the main post to repair the comment. A local cancellation is available only before handoff. It cannot recall remote work.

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
  UUID with its numeric version as `workflow-id@version` only in Channel Manager’s runtime assignment. Do not reuse either reference
  for another identity. The declaration is scenario-owned configuration, while Device Control
  keeps the protected browser state in its own encrypted store.
- Verify that the operator has the scoped credential-authority access required by the approved Device Control
  workflow. The workflow receives the queue ID as `ACTION_ID`. Channel Manager stores only the authority reference. Keep credentials, cookies and session contents out of its database, API responses and logs.
- Queue one non-destructive, platform-approved test action through the normal
  non-publication action queue. Capture its action ID, browser execution ID, timestamps,
  outcome URL or platform-post ID, and any artifacts in the action evidence. The
  execution-review endpoint returns only Device Control status and stable artifact identifiers. Independently verify the platform result before marking the action complete.

A timeout, disconnect or failed workflow may follow a remote effect. Leave the action on hold. Use **Recover receipt** or `channel-manager release recover-browser --action-id "$ACTION_ID"` to look up the original execution without submitting it again. A recovered execution ID proves only that Device Control knows this operation. Inspect the result before recording any completion. Keep the incident and original IDs in private operational records. Never substitute a manual action for a missing browser acknowledgement.

The shipped browser path refuses publication and personal identities. The X descriptor also requires manual operation. The private workflow fixtures establish recovery behavior only. They give no platform approval.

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
| Credential authority unreachable | Control-plane credential authority health | Check any original attempt. Leave uncertain work on hold. | No action is ever marked complete on a credential failure. |
| Descriptor edit not taking effect | Confirm the lifecycle was restarted against the intended immutable descriptor directory. | Stop, inspect the descriptor JSON, and restart through `make restart`; descriptors are read and validated at boot. | A descriptor validation failure blocks startup loudly; read the error. |

## Backup / Restore

Local SQLite. What matters is which parts are reconstructable, because the answer
is "almost none of them."

| Data | Backup Procedure | Restore Procedure | Status |
|---|---|---|---|
| SQLite database | Back up the entire resolved SQLite store consistently, including workspace and result receipts. | Restore the file with the scenario stopped. | **Irreplaceable.** Action records, release records, metric observations, and program observations are the only record of what was done as real accounts, and no second copy exists anywhere as described in [stored records](../concepts/DATA.md). |
| Descriptors under `data/` | Versioned in git. | Restore the files, then restart the lifecycle so boot-time validation reloads them. | Fully recoverable. |
| Baselines | None needed. | Recomputed from observations. | Rebuildable cache. |
| Credentials | **Not here.** The credential authority owns them and has its own recovery-bundle story. | n/a | Backing up this database never backs up a credential — by design. |

Restore to a separate private location first. Keep the original and the backup unchanged. Compare the complete workspace revision, account ledger, action IDs and `channel_release` rows. Verify SQLite integrity. Compare the latest known attempts and remote facts since the backup with each original owner. A stale backup may predate an accepted handoff. In that case, a local due state cannot authorize another attempt.

The first current writer moves historical receipts into the release ledger inside its transaction. A read alone leaves the old document intact. A migrated installation refuses legacy overwrites. Restore the matching binary and database together. If there is no proof that the backup covers a possible effect, isolate the restored copy and escalate to the operator.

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
