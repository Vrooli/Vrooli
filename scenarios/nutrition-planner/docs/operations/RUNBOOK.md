# Runbook — Nutrition Planner

This document records operator procedures for running, diagnosing,
recovering, and maintaining the scenario.

The working product name is **Nooch** (formerly Daily; decision D-042). Scenario id is `nutrition-planner`.
All state lives in one local SQLite database plus the build artifacts; the
database is **user-owned and non-regenerable**.


Use this document to answer:

- How do I start, stop, and inspect the scenario?
- What checks should I run during an incident?
- How do I back up or restore state?
- Where should operational issues be recorded?

## Start / Stop / Status

Use the scenario lifecycle. Do **not** start the API or UI binaries
directly — the lifecycle owns process naming, ports, health checks, logs,
and recovery.

```bash
# From the scenario directory
make setup        # build/install; wraps `vrooli scenario setup`
make start        # start API + UI; wraps `vrooli scenario start`
vrooli scenario wait nutrition-planner  # once after start/restart
make status       # lifecycle status and health
make logs         # tail lifecycle-managed API/UI logs
make stop         # stop the scenario
make test         # run the scenario test suite

# Equivalent control-plane surface
vrooli scenario start nutrition-planner
vrooli scenario wait nutrition-planner
vrooli scenario status nutrition-planner
vrooli scenario logs nutrition-planner
vrooli scenario stop nutrition-planner
```

Health endpoints: API `/health` and UI `/health`, as declared in
`.vrooli/service.json`. Ports come from the lifecycle (read them from a
one-time `vrooli scenario status nutrition-planner` snapshot); never hard-code them. Run the wait command once after each start or restart; status is a point-in-time snapshot, not a readiness polling loop. The CLI
(`nutrition-planner status`) is a typed interface to the same local dataset.
A health check proves process and database availability, not that expected
personal records are present.

## Common Incidents

| Symptom | Checks | Fix | Escalation |
|---|---|---|---|
| Scenario does not start | `make status`, `make logs` | `make restart`, then run `vrooli scenario wait nutrition-planner` once and inspect lifecycle logs | Record recurring failures in [`../internal/PROBLEMS.md`](../internal/PROBLEMS.md). |
| A sign-in prompt or access error appears | Check that the local UI and API are from the same build and inspect safe API errors | Nooch has no sign-in. Keep its listener on a trusted local host/network; do not expose it publicly. | See [deployment trust boundary](DEPLOYMENT.md). |
| Settings data health shows a parse error | Check the diagnostics response in the browser network panel | Compare the UI and API responses using the [diagnostics troubleshooting steps](../guides/troubleshooting.md#settings-data-health-shows-a-parse-error) | Check the API logs if the direct request fails. |
| A meal image is missing or looks wrong | Asset manifest entry (approval, appearance, recipe revision compatibility); the safe fallback diagnostic in the logs | Expected fallback to editorial or minimal is not an incident. For a wrong or rejected curated asset, regenerate it through the asset procedure below; never hot-swap an unreviewed image. | Record the asset id and reason in `docs/internal/REDESIGN_LEDGER.md`. |
| API or database unavailable | `/health` payload, SQLite file exists and is writable, API logs | `make setup`; verify the storage path resolves for this scenario id, then `make restart`. If the file is corrupt, go to Backup / Restore. | A lost or unreadable database is data loss, not an incident to retry. Preserve a quarantine copy before any restore. |
| Migration mismatch (API refuses to start or reports a version error) | API health/log output naming the expected migration version; the database's recorded schema version | Do not delete the database. Restore a pre-migration checkpoint, or run the documented migration path. `SYS-05` requires testing upgrades on a populated database. | If no checkpoint exists, escalate before touching schema — do not guess. |
| Provider or AI unavailable | Job state (`queued`/`running`/`failed`), provider configured-vs-unavailable signal, safe error code | Expected. Use the prominent manual fallback: manual capture, manual prices, deterministic planning. No core flow is blocked. | Only escalate if manual fallback is missing or a job is stuck `running` past its budget. |
| Import or restore failure | Staging report, checkpoint presence, `UNSUPPORTED_IMPORT_VERSION` / `IMPORT_LIMIT_EXCEEDED` / `VALIDATION_FAILED` code | Application is transactional and all-or-nothing; cancel leaves current state untouched. If restore failed after a checkpoint was created, the old usable state must still be available. | If a partial write is observed, stop and escalate — that violates `SYS-02`. |
| Stale save conflict (`REVISION_CONFLICT` / `STALE_INPUTS`) | The conflict payload: entity type, expected vs current revision, suggested action | Keep the local draft; offer reload/compare. Never let a refresh discard the user's work. Re-apply against the current revision. | Recurring conflicts on one entity may indicate a client bug — record it. |
| PDF generation failure | API logs for the render path, requested layout/scope, whether an input snapshot exists | Retry generation from the immutable input snapshot. A failed PDF must not mutate plan data. | If long exports repeatedly fail, check the job budget and disk space; record the case. |
| CLI talks to an old or wrong API | `nutrition-planner status`, configured API base/port | Reinstall via `make setup`; use the scenario-prefixed env vars, not un-prefixed `API_PORT`. | Update [`../reference/cli-commands.md`](../reference/cli-commands.md) if a command changed. |

**The idempotency rule that governs every recovery.** A retry of a purchase,
a consumption event, a prepared-batch creation, an import/restore, or a
plan apply **must never apply the same effect twice** (`DOM-07` #12,
`SYS-02`). If a request committed but its response was lost, resolve by
re-reading the operation result or reusing the same idempotency key — do not
issue a fresh logical mutation. A conflict is not a network error and is
handled by revision compare, not by blind retry.

## Backup and restore

The one local dataset is personal and cannot be regenerated. The Transfer
center's versioned JSON is a structured data portability format, not a complete
backup: generated artwork, retained source-image bytes, and operator prompt
edits are omitted. Use the full-backup helper for a complete bundle of the
database, DataDir, and ConfigDir.

**Full backup:** first capture the live `SCENARIO_DATA_DIR` while the API
process is running, then stop Nooch before creating a point-in-time bundle. The
helper uses SQLite's backup API so committed WAL pages are included in a
standalone database snapshot; stopping the service also keeps that database
snapshot coordinated with DataDir and ConfigDir.
The storage placement inventory resolves ConfigDir and reports the declared
class-root DB path. A local development lifecycle may override the data root;
use the live process environment for the database and artwork DataDir. These
commands are for Linux (`/proc`) and require `jq`, `storage-manager`, and the
Vrooli CLI. Run them from the Nutrition Planner scenario directory and in one
shell so the captured variables remain available.

```bash
umask 077
INFO_JSON="$(vrooli scenario info nutrition-planner --json)"
API_PID="$(jq -er '[.runtime.process_records[] | select(.step == "start-api" and .status == "running")] | if length == 1 then .[0].pid else error("expected one running Nutrition Planner API process") end' <<<"$INFO_JSON")"
DATA_DIR="$(tr '\0' '\n' < "/proc/$API_PID/environ" | sed -n 's/^SCENARIO_DATA_DIR=//p')"
test -n "$DATA_DIR" || { echo "SCENARIO_DATA_DIR missing from API process" >&2; exit 1; }
DATABASE="$DATA_DIR/nutrition-planner.db"
PLACEMENT_JSON="$(storage-manager storage placement --json)"
DECLARED_DATABASE="$(jq -er '[.owners[] | select(.kind == "scenario" and .owner == "nutrition-planner" and .entry == "nutrition-planner-db")] | if length == 1 then .[0].path else error("expected exactly one nutrition-planner-db path") end' <<<"$PLACEMENT_JSON")"
CONFIG_FILE="$(jq -er '[.owners[] | select(.kind == "scenario" and .owner == "nutrition-planner" and .entry == "artwork-prompt-config")] | if length == 1 then .[0].path else error("expected exactly one artwork-prompt-config path") end' <<<"$PLACEMENT_JSON")"
CONFIG_DIR="$(dirname "$CONFIG_FILE")"
test -f "$DATABASE" || { echo "Live database not found: $DATABASE" >&2; exit 1; }
OUTPUT_DIR="$HOME/backups/nooch"
mkdir -p "$CONFIG_DIR" "$OUTPUT_DIR"
printf 'Live database: %s\nLive DataDir: %s\nDeclared class-root database: %s\nConfigDir: %s\n' "$DATABASE" "$DATA_DIR" "$DECLARED_DATABASE" "$CONFIG_DIR"
vrooli scenario stop nutrition-planner
python3 scripts/full-backup.py create \
  --database "$DATABASE" \
  --data-dir "$DATA_DIR" \
  --config-dir "$CONFIG_DIR" \
  --output "$OUTPUT_DIR/nooch-$(date +%F-%H%M%S).zip"
```

The archive includes all three paths, including generated artwork blobs and
edited prompt themes. Its manifest records every file's size and SHA-256
digest. The helper creates an **unencrypted ZIP**; its restrictive file mode
does not encrypt its contents. Anyone with access to the archive can read the
personal data and images. Store it on access-controlled storage and encrypt it
with an operator-controlled tool if required. There is no scheduler.

**Verify:** confirm the copied database opens read-only, expected records are
present, and each artwork/source-image content hash has a matching file under
`artwork/sha256/` or `recipe-imports/sha256/`. The restore helper validates all
recorded sizes and hashes before it writes any destination.

**Restore:** capture the live paths and preserve the current state in a
separate full backup before replacing anything. Keep this in the same shell;
the restore helper replaces the database and clears/repopulates DataDir and
ConfigDir from the selected archive.

```bash
umask 077
INFO_JSON="$(vrooli scenario info nutrition-planner --json)"
API_PID="$(jq -er '[.runtime.process_records[] | select(.step == "start-api" and .status == "running")] | if length == 1 then .[0].pid else error("expected one running Nutrition Planner API process") end' <<<"$INFO_JSON")"
DATA_DIR="$(tr '\0' '\n' < "/proc/$API_PID/environ" | sed -n 's/^SCENARIO_DATA_DIR=//p')"
test -n "$DATA_DIR" || { echo "SCENARIO_DATA_DIR missing from API process" >&2; exit 1; }
DATABASE="$DATA_DIR/nutrition-planner.db"
PLACEMENT_JSON="$(storage-manager storage placement --json)"
CONFIG_FILE="$(jq -er '[.owners[] | select(.kind == "scenario" and .owner == "nutrition-planner" and .entry == "artwork-prompt-config")] | if length == 1 then .[0].path else error("expected exactly one artwork-prompt-config path") end' <<<"$PLACEMENT_JSON")"
CONFIG_DIR="$(dirname "$CONFIG_FILE")"
OUTPUT_DIR="$HOME/backups/nooch"
mkdir -p "$CONFIG_DIR" "$OUTPUT_DIR"
printf 'Live database: %s\nLive DataDir: %s\nConfigDir: %s\n' "$DATABASE" "$DATA_DIR" "$CONFIG_DIR"
vrooli scenario stop nutrition-planner
python3 scripts/full-backup.py create \
  --database "$DATABASE" \
  --data-dir "$DATA_DIR" \
  --config-dir "$CONFIG_DIR" \
  --output "$OUTPUT_DIR/pre-restore-$(date +%F-%H%M%S).zip"
read -r -p "Path to the exact full-backup ZIP to restore: " BUNDLE
test -f "$BUNDLE" || { echo "Backup ZIP not found: $BUNDLE" >&2; exit 1; }
python3 scripts/full-backup.py restore \
  --bundle "$BUNDLE" \
  --database "$DATABASE" \
  --data-dir "$DATA_DIR" \
  --config-dir "$CONFIG_DIR"
```

Then start through the scenario lifecycle. Check health, expected
recipe/plan/intake records, and artwork hashes. Do not combine files from
different snapshots. If only JSON transfer is available, use its staged
review-before-write import; it restores supported structured records but not
generated artwork or other manifested omissions. Unknown values must remain
unknown, not become zero.

| Data | Current recovery path | Limitation |
|---|---|---|
| Structured local records | Versioned JSON export and staged import | Data portability only; not a complete backup. Follow its omission manifest; it omits generated and retained source-image bytes and operator prompt edits. |
| Database and generated artwork | Stopped-service `scripts/full-backup.py` bundle of SQLite plus full DataDir | Operator-triggered; no scheduler. |
| Prompt themes | Copy ConfigDir with the same backup | Embedded defaults can recreate the file, but operator edits cannot. |
| Curated imagery | Restore through the application build and source-controlled UI assets | Some historical prompt/model/cost provenance was not retained. |
| Provider credentials | Not stored by Nooch | Re-resolve through the owning platform scenario if needed. |

### Migration-only recovery of a retained pre-D-046 dataset

Use this procedure only when upgrading a pre-D-046 installation left a known,
needed dataset outside the normal single local dataset. It is not a normal way
to browse, switch, or manage datasets. Prefer restoring a complete backup or
using the app's staged JSON import when that contains the needed records. Do not
merge datasets or select an ID based on its name alone. If you cannot identify
the needed records safely, stop and preserve the database for migration help.

First stop Nooch and create a full backup using the procedure above. Using the
same `DATABASE` path, inspect only the compatibility table:

```bash
sqlite3 -readonly "$DATABASE" \
  "SELECT id, name, created_at FROM workspaces WHERE owner_subject='nutrition-planner:local' AND id != 'nooch-demo' ORDER BY created_at DESC, id DESC;"
```

Only if you have identified the exact pre-D-046 dataset to recover, stop Nooch
and create `<ConfigDir>/active-dataset.json` with owner-only access:

```bash
umask 077
cat > "$CONFIG_DIR/active-dataset.json" <<'JSON'
{"version":1,"activeDatasetId":"<verified-dataset-id>"}
JSON
chmod 600 "$CONFIG_DIR/active-dataset.json"
```

Start Nooch through the scenario lifecycle. The app binds to that one selected
dataset for all normal operations; this file is an operator recovery override,
not a client-facing selector or an access boundary. Export or inspect only the
records needed for recovery, then remove the override and restart before
resuming ordinary use: `rm "$CONFIG_DIR/active-dataset.json"`. Do not merge
conflicting profiles, plans, or history.

## Maintenance Tasks

| Task | Frequency | Command / Procedure |
|---|---|---|
| Validate tests | before handoff / release | `make test` (or `vrooli scenario test nutrition-planner --phases <relevant>`) |
| Inspect logs | as needed | `make logs` |
| Verify export round-trip | each release | Export, import into a clean disposable local dataset, compare semantic content (`ACT-029`). |
| Test migration on populated data | each schema change | Upgrade a copy of a populated database before shipping (`SYS-05`). |
| Regenerate endpoints | after API endpoint changes | `make endpoints` |
| Regenerate UI strings | after i18n changes | `cd ui && pnpm strings:gen` |
| Inspect PDFs/CSV | each release | Open the generated recipe/week PDFs and CSV bytes; do not trust HTTP 200 (`ACT-031`). |
| Review data health | weekly while in use | Unresolved ingredients, aged price observations, unknown targets, failed scheduled jobs (`OPS-02`). |
| Inspect example plan | as needed | Open the [shared read-only demo](https://nutrition-planner.itsagitime.com/). The local install has no demo switch or seed target. Test Genie fixture seeding is isolated from the personal database. |
| Produce or replace a curated asset | when an asset is missing, rejected, or its recipe revision changed | Generate or edit through image-tools (`image-tools ai generate`, `ai edit`, `ai bg-removal`, then `image-tools ops convert`/`compress` for renditions; check flags with `image-tools ai <op> --help` and job progress with `image-tools jobs help`). Review at real UI sizes against R19.3, record prompt version, reference hashes, model role, reported cost, and reviewer in the asset manifest, then validate the manifest (D-029). Never crop concept mockups into assets. |
| Validate the asset manifest | after any asset change | **Planned:** a manifest validator (ids, hashes, dimensions, required metadata, safe-text rectangles within bounds, approval state) run as part of the unit or structure phase. |
| Review generation usage | while in-app generation is enabled | Settings › Generation & usage shows period usage, reservations, and queued jobs; a reservation that never settles stays pending, not free (R18.3). |

## Escalation

Record known operational issues in
[`../internal/PROBLEMS.md`](../internal/PROBLEMS.md). Append meaningful
completed work to [`../internal/PROGRESS.md`](../internal/PROGRESS.md).
For a suspected data-loss or unexpected local data exposure event, also read
[`../internal/SECURITY.md`](../internal/SECURITY.md) before acting; preserve
evidence rather than repairing in place.

## Cross-References

- [`DEPLOYMENT.md`](DEPLOYMENT.md) — local deployment and release checklist
- [`OBSERVABILITY.md`](OBSERVABILITY.md) — logs, metrics, and health signals
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — common fixes
- [`../reference/configuration.md`](../reference/configuration.md) — runtime configuration
- [`../internal/SECURITY.md`](../internal/SECURITY.md) — local trust boundary and secret handling
- [`../internal/REDESIGN_PLAN.md`](../internal/REDESIGN_PLAN.md) — blockers, build order, and the artwork workflow
- [`../reference/product-specification.md`](../reference/product-specification.md) — R19, R22, R25, and Appendix A sections 11, 17, and 18
