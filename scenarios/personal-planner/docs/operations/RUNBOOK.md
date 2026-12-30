# Runbook — Personal Planner

## Purpose Of This Document

On the local installation, Personal Planner opens the same saved plan on
the computer and through Portal on the home network. Find current acceptance and runtime notes in
[TESTING](../internal/TESTING.md) and [PROBLEMS](../internal/PROBLEMS.md).

Current access and evidence navigation:

- **No sign-in by default on this computer.** In the default `remote_vrooli`
  mode, a caller at this computer with no verified identity opens the
  installation owner's workspace through api-core's UI availability fallback
  (`workspaceaccess.OwnerUIAvailability`, source `ui_fail_open`; see
  [Authorization](../../../../docs/concepts/AUTHORIZATION.md)). Local UI and
  routed CLI callers keep that frictionless path. A nonlocal anonymous caller
  never receives the owner fallback; access from another computer requires an
  explicit owner sign-in or managed provider identity verified by the API. A
  verified Vrooli sign-in keeps its own workspace, explicit credentials (a CLI
  or service token, an Access assertion) stay with their verifier, delegated
  agents and Test Genie leases keep their boundaries, and the `/shared` viewer
  still resolves its recipient from the caller. Cross-site browser requests are
  refused.
- **Restrictive access is opt-in.** `local_multi_user` requires every caller to
  identify itself and opens each person's own workspace. `personal_local`
  restricts Planner to the same OS user on the local machine; do not expose it
  through a tunnel or shared network.
- **Writable shadow** uses `personal-planner@shadow`. Resolve its ports with
  the lifecycle and verify the actual upstream and fixture workspace before
  writing. The reference-scale browser suite uses an isolated routed Test
  Genie lease.
- Reuse healthy instances; do not restart services for documentation work.

Incident, backup and maintenance descriptions for unverified jobs are intended
behavior, not proof of a current capability.

Use this document to answer:

- How do I start, stop, and inspect the scenario?
- What do I check when a dependency, provider, job, or port misbehaves?
- How do I back up state and restore it safely into a clean workspace?
- What routine maintenance keeps jobs and storage healthy?
- Where do operational defects get filed?

## Portfolio schedule outage and recovery

For Portfolio schedule reader setup and its projection contract, use the
[Planner Portfolio operations guide](PORTFOLIO.md). During a Portfolio or
reader-transport outage, keep using Planner for personal work and treat the
Portfolio date tags on the Calendar only as last-known context:

1. Read `GET /api/v1/portfolio-read/schedule` and note the source state,
   freshness, revision, and observation time. A stale or unavailable source
   does not mean the schedule is empty or that the time is free.
2. If Planner was restarted, read the saved observation through the same
   authorized Planner workspace before judging whether its local last-good
   copy survived. The read-only `GET /api/v1/portfolio-read/schedule` route
   exposes the saved observation and last-good copy; do not edit Planner's
   cache or read Portfolio feed files directly.
3. After Portfolio or the configured transport is available again, request
   `POST /api/v1/portfolio-read/schedule/refresh`. Confirm that the source is available and fresh and
   inspect its revision and observation time. A corrected revision should be
   visible as the refreshed projection; an unchanged stale revision is not
   recovery evidence. If it remains unavailable, stale, partial, or
   incompatible, route the reader/producer fault
   to its owner.
4. Recheck personal accepted allocations after refresh. Projection replay is
   a read of source-owned schedule facts; it does not accept, move, complete,
   or withdraw Planner allocations or Portfolio work.

This sequence relies on the saved-observation and last-good behavior described
in [PORTFOLIO.md](PORTFOLIO.md). It does not establish a live transport,
cross-host reader, or source-owner recovery path; those require their existing
operator and owner authority.

## Start / Stop / Status

Run everything through the lifecycle from the scenario directory. **Never
run the API or UI binaries directly** — the lifecycle owns process
naming, port allocation, health checks, and logs, and running a binary by
hand bypasses all of it.

```bash
make setup     # wraps `vrooli scenario setup`  — build + install deps/CLI
make start     # wraps `vrooli scenario start`  — start API + UI + resources
make status    # wraps `vrooli scenario status` — running surfaces and ports
make logs      # wraps `vrooli scenario logs`   — tail API + UI logs
make stop      # wraps `vrooli scenario stop`   — clean shutdown
make restart   # stop then start (preferred over restarting one surface)
make test      # wraps `vrooli scenario test`   — validation lifecycle
```

Equivalent control-plane forms (`vrooli scenario start|stop|status|test
personal-planner`) are fine. Resolve a live port with
`vrooli scenario port personal-planner API_PORT` (or `UI_PORT`). Both
surfaces expose `/health`.

## Common Incidents

| Symptom | Checks | Response |
|---|---|---|
| **Scenario will not start** | `make status` and `make logs`. | Check the reported lifecycle component, storage or port failure. The scenario-authenticator is optional for startup. |
| **Planner won't open** | Check Planner's API and UI health, the Portal connection, and the running mode in `vrooli scenario status personal-planner`. | For the TV, use Portal's Home LAN connection. For an explicit hosted deployment, check the configured Vrooli access provider. The **Retry** action rechecks the connection. |
| **notification-hub down/degraded** | Settings → Reminders reports the latest acceptance or unconfirmed attempt; check `make status` for the dependency. | In-app reminders remain available. Planner retries the same Hub key while the reminder is relevant and quiet hours permit. Notification Hub owns delivery attempts and receipts after acceptance. |
| **External provider outage / rate limit** | Settings → Calendars and Settings → About: last successful refresh, current problem, next retry, affected scope; provider freshness metric | Bounded exponential backoff with jitter runs automatically. Last-known busy intervals are **retained with a freshness warning**; feasibility is marked uncertain. **Never treat a provider failure as newly free time.** No manual action unless the outage persists past the backoff horizon. |
| **Provider reauth required** | `PROVIDER_REAUTH_REQUIRED` surfaced in Settings → Calendars ("needs signing in again"); credential owner state | Token expired/revoked. Reconnect through the provider connection flow; stale busy facts are retained meanwhile. Do not paste tokens into logs or configs — credentials live only in the credential owner. |
| **Provider cursor invalidated** | sync failure logs; cursor state for the connection/calendar/query scope | A **scoped full resync** rebuilds a replacement snapshot and is switched in only after success; native tasks/schedules/history are untouched. A moved recurring instance keeps its stable original-instance key. |
| **Stale forecast** | Open the goal's "When will it land?" and check its refresh status and provider freshness. | The outlook requests a fresh snapshot on opening and after visible material edits. The prior result stays labeled while refresh is pending. Accepted schedule edits still require explicit review. |
| **Stuck job lease** | job status: attempts, next retry, last error class, terminal unresolved state; pending outbox age; cursor advancement | Jobs use leases with observable statuses; a crashed worker must **not** strand a permanent active lock. If a lease is held with no progress, the recovery is lease expiry/reclaim, not a manual DB edit. Watch for tight loops on invalid credentials or unsupported source commands — those must back off, not spin. |
| **Port conflict** | `make status`; a previous instance still holding `API_PORT`/`UI_PORT` | `make restart`. The lifecycle reallocates ports; do not pin a port by hand. |
| **API unhealthy** | `/health` on `API_PORT`; SQLite path writable; API logs via `make logs` | `make setup` to rebuild, verify the data directory is writable. On a SQLite write failure the command returns a **failed** state and preserves user input with retry/export — it never claims saved. |
| **UI blank or stale** | `/health` on `UI_PORT`; browser console; `ui/dist` freshness | `make setup` then `make restart` to rebuild the bundle. |
| **CLI talks to an old API** | `personal-planner status`; resolved API base | Reinstall via `make setup` so the CLI picks up the current resolved port and token. |

## Adopt the legacy database into a private workspace

Run this one-time copy before the designated owner opens the new workspace.
The operator selects the owner of the entire legacy database, including any
records that predate ownership records. Use the same storage namespace and
data directory as the intended Planner instance.

1. Stop that Planner instance through the lifecycle and confirm its API and
   any process using its SQLite files are stopped. Retain the legacy database
   and its SQLite sidecars during the operation.
2. From `scenarios/personal-planner/api`, run the command with the exact
   subject and issuer of the owner's verified identity. The command expects
   identity identifiers only.

   ```sh
   go run ./cmd/adopt-legacy \
     --owner-source scenario_authenticator \
     --owner-issuer '<verified issuer>' \
     --owner-subject '<verified subject>'
   ```

   Use `cloudflare_access` for an unbound Cloudflare Access identity. For an
   identity explicitly bound by Planner's auth policy, use `--owner-source
   bound --owner-subject '<canonical subject>'` and omit the issuer. For the
   default local installation, use `--owner-source personal_local
   --owner-subject personal-planner:local-owner` and omit the issuer.
3. Save the JSON receipt. Its workspace key identifies the new database
   under `workspaces/` beside `personal-planner.db`. The counts show newly
   assigned calendar events, goals, profiles and availability records. If
   the command reports that it published the workspace but could not write
   the receipt, verify the destination using the key in the error before
   retrying. A repeat adoption will refuse the existing destination.
4. Start Planner and verify the expected records appear. For remote and
   multi-user deployments, also confirm a second identity sees its own data.

The command stages a private copy, includes committed WAL content, and
preserves the source database and sidecars. Existing ownership for the
selected subject, revisions, calendar command receipts and cached provider
records carry forward. The copy performs no provider operations. It refuses
an existing destination or destination sidecar, any disagreeing owner record,
and settings that exist in both the legacy and owner-scoped tables. Keep the
original for reconciliation if the command reports one of those conflicts.

To reverse a cutover, stop Planner and move the adopted workspace and its
sidecars together to a private recovery directory. Preserve any records
created after the cutover for reconciliation. The legacy database stays
available for a corrected offline copy.

## Backup / Restore

- **Backup — native versioned JSON export.** Export produces a
  self-describing package: format version, export time, timezone/policy
  metadata, stable IDs, provenance, native records, allocations,
  meaningful revisions, and actuals — enough to interpret and restore. It
  **excludes** credentials, access/session tokens, reusable share
  secrets, and unnecessary private infrastructure IDs. CSV summaries are
  for actuals/estimates; native backup exports carry the selected history
  needed for restoration and label that choice. Downloadable export
  artifacts are authenticated and regenerable (24-hour default retention).
- **Restore — validated native import into a verified empty workspace.**
  Review the counts and validation before confirming the digest. Large
  restores show progress and support cancellation before commit. A replay
  uses the stored receipt. See [Workspace portability](WORKSPACE-PORTABILITY.md).
- **Restored state is inactive / needs-review, by design:**
  - Restored **provider connections** require reconnection (no tokens are
    in the export).
  - Restored **share grants** are inactive until re-granted.
  - A restored **running focus session** becomes "needs review," never
    assumed-productive elapsed work.
- **ICS import/export** is a separate manual fallback, not a live
  connection: import previews with duplicate detection, provenance, and
  bounded recurrence expansion, and never fetches URLs embedded in
  descriptions; export never routes private notes through a
  commitment-share path.
- Always **verify a restore before any cutover** (see DEPLOYMENT
  Rollback): a snapshot you have not test-restored is not a backup you can
  rely on.

## Maintenance Tasks

| Task | Cadence | Procedure / What to check |
|---|---|---|
| Cursor health | ongoing | Confirm each provider connection/calendar/query cursor is advancing only after a batch is durably processed; a stalled cursor points at a sync failure or invalidation. |
| Reminder delivery status | ongoing | Settings → Reminders shows waiting, accepted, retrying or unresolved. Unconfirmed work expires at the relevance or quiet cutoff. Review the Hub receipt after acceptance. Planner keeps recent delivery states for seven days. |
| Job status review | ongoing | For each job (provider sync, occurrence expansion, forecast refresh, reminder dispatch, source command retry, learning analysis, share maintenance, cleanup): check attempts, next retry, last error class, and terminal unresolved state; ensure none spin on invalid credentials or unsupported source commands. |
| Cleanup / retention | scheduled | Cleanup preserves user-authored history and bounds transient job/log data per the retention defaults in [`../concepts/DATA.md`](../concepts/DATA.md). Source-receipt cleanup must **never** let an old replay resurrect deleted work — durable origin uniqueness/tombstones are kept. |
| Validate tests | before handoff / release | `make test`; the R1 acceptance suite (T01–T36) is the authoritative evidence. |
| Inspect logs | as needed | `make logs`. |

## Escalation

Capture operational defects with `vrooli-memory remember`. Include the affected scenario and available evidence. Do not carry a private host-repair
implementation in this scenario: detection and remediation of host state
belong to the control plane; Personal Planner may observe and report host
state but must not repair it. Append meaningful completed operational work
to [`../internal/PROGRESS.md`](../internal/PROGRESS.md).

## Cross-References

- [`DEPLOYMENT.md`](DEPLOYMENT.md) — tiers, release checklist, rollback
- [`OBSERVABILITY.md`](OBSERVABILITY.md) — signals, logs, metrics, alerts
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md) — dependency contract and failure modes
- [`../concepts/DATA.md`](../concepts/DATA.md) — storage, import/export, retention, deletion
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — common first-boot fixes
- [`../reference/configuration.md`](../reference/configuration.md) — runtime configuration
