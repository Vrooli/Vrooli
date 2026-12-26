# Data ownership and recovery

The API opens a routed SQLite store for the selected instance. [The service manifest](../../.vrooli/service.json) declares the database, WAL, shared memory, retained media, captures, projects, session profiles and seed state. Resolve the actual instance paths before maintenance. A development checkout, private desktop installation and test variant can have different roots.

## Ownership

| Record | Owner | Boundary |
| --- | --- | --- |
| Device identity, alias, transport, session, receipt, audit and WebView attachment | [Native control](../../api/internal/control/service.go) | A new endpoint cannot grant access to an unrelated device. |
| Desktop session and command state | [Session store](../../api/internal/sessions/desktop.sql) | Keep display, epoch, timestamps and outcomes. Video, clipboard and transport secrets remain transient. |
| Native procedure results | [Retained runs](../../api/internal/flows/retained_runs.sql) and [desktop runs](../../api/internal/flows/desktop_runs.sql) | A process-local result is not a durable program. Explicit retention and replay have separate requirements. |
| Browser projects, graph versions and executions | [Core schema](../../api/browser/internal/core/schema.sql) and [execution writer](../../api/browser/automation/execution-writer) | An execution index points to the result and its media. Preserve the referenced files with the database. |
| Browser timeline and restore state | [Recording](../../api/browser/internal/recording/schema.sql) and [recovery](../../api/browser/internal/recovery/schema.sql) | A durable checkpoint cannot recreate an expired control grant. |
| Human demonstrations | [Surface recording](../../api/internal/surfaces/schema.sql) | One active recording per owner and surface. Sequence numbers order up to 4,096 actions. Stop at loss of authority. |
| Authoring, references, reports, schedules and checks | [Workbench](../../api/internal/workbench/schema.sql) | Scope by owner and exact revision. Source files in another repository remain there. |
| Local or purchased verification | [Job store](../../api/internal/verification/store.go) | Buyer handoff and local evidence have independent expiry. Interrupted jobs cannot be silently repeated. |
| AI run review | [Run reservation](../../api/browser/internal/core/schema.sql) and [inference handler](../../api/browser/handlers/ai/analysis.go) | Reserve once per approved operation. Retain only the structured result. AI Gateway and Commerce reconcile the charge. |
| Past browser usage | [Offline history](../../ops/import_history.sql) | Preserve old usage records for review. Only the original billing owner can reconcile a pending delivery. |
| Connection metadata | [Browserbase binding](../../api/internal/surfaces/browserbase.go) and [native authentication](../../api/internal/auth) | Persist a reference, scope and policy. The credential service holds the secret. |

## Back up and restore

Quiesce writers and check active leases, recordings, runs, orders and scheduled work first. Back up SQLite with its online backup interface or copy a cleanly stopped database with all required journal files. Capture the matching artifact roots, profile metadata and credential recovery requirements. Treat all copies as private.

Restore to an isolated destination. Verify database integrity and foreign keys. Compare execution and timeline counts and check that every result path resolves inside the intended owner root or an explicitly retained external project. Check the oldest protected recording and a recent one. Keep jobs and timers disabled until reviewed. Database recovery alone cannot establish the state of a remote process or a payment.

## Import a retired local browser store

[The offline importer](../../ops/import_browser.py) is for a one-time move from two stopped installations. It builds a separate candidate and refuses an existing output, overlapping artifact roots, live device turns, pending browser runs, unrecognized populated tables and conflicting target rows. It closes stale recording markers, expires stale device turns, disables imported schedules and leaves the previous delivery queue with its original owner.

```sh
python3 ops/import_browser.py --device "$DEVICE_DB" --browser "$BROWSER_DB" \
  --from-root "$OLD_ARTIFACT_ROOT" --to-root "$NEW_ARTIFACT_ROOT" \
  --output "$PRIVATE_DIR/candidate.db"
```

Copy the retained directories separately before checking the result. Review the JSON receipt for unresolved results and held delivery attempts. Never replay an old billing queue. Preserve the original stores until a separately opened candidate and its artifact references have been verified. The live API reads one database. It has no fallback to the original installation.

## Retention and deletion

[Browser retention](../../api/browser/services/retention/retention.go) considers terminal executions, current protections, age and storage pressure. The current manifest budgets seven days and 20 GiB for recordings. A budget is an upper limit, not an archive guarantee. An execution outside a backup's time window can legitimately have expired. Verify against the matching artifact snapshot.

A native recording stop can be uncertain even if video bytes were recovered. Use the recording inspection operation under the current device lease. An ADB wrapper exiting does not prove the remote recorder exited. Keep the recovered reference independent of restoration status. Avoid repeating an uncertain stop or assuming the next process inherited the original handle.

See [capture privacy](REDACTION.md) for image masks, video limits and protected Android history. Screen access alone never authorizes publication.
