# Troubleshooting Tarazed

Start with the symptom. For a standalone installer use the [desktop instructions](../operations/DEPLOYMENT.md). The lifecycle commands below apply to the Vrooli scenario. Run Make from `scenarios/image-tools`.

## The app will not open

Check `make status` and `make logs`. If stopped, use `make start` and then `vrooli scenario wait image-tools` once. For an address collision, let the lifecycle reconcile its processes. After a necessary `make restart`, use the same wait command. Never kill an arbitrary port holder.

Use `vrooli scenario port image-tools UI_PORT` to find the current browser port. On the host, open `http://127.0.0.1:PORT` with that port. A phone needs the authorized tunnel. Keep the home relay and API on loopback.

If the UI works but the CLI cannot connect, compare `image-tools status --json` with the [API address precedence](../reference/configuration.md#api-base-resolution-precedence). Check the [CLI configuration file](../reference/configuration.md#cli-config-file) for an old target. If `vrooli` itself is missing, run the repository setup from the workspace root and open a new shell.

## Photos are missing or access is denied

- Confirm the installation, owner and `GET /api/v1/access` response. In Guest view, private, covered and trashed media disappear. The owner exits with the temporary code. Clearing browser storage cannot unlock the server.
- On shared installations, 401 means an accepted identity is missing. A 403 may mean the caller lacks the necessary role or the operation is restricted. Check [access settings](../reference/configuration.md#home-shared-installations-and-guest-view) before changing configuration.
- A linked original returning 410 has moved, changed or become unavailable. Reconnect its disk or import a copy of the same bytes. A thumbnail cannot reproduce an original.
- For an interrupted import, check **Activity** and the [source-specific recovery steps](../reference/library.md#bring-pictures-in). A configured scan resumes automatically. A CLI folder upload needs its previous manifest and run ID.
- For a restore conflict, choose an empty collection. Do not erase the existing collection. Follow [backup and restore](../operations/RUNBOOK.md#backup--restore).

## Editing or Send out stopped

| Symptom | What to do |
|---|---|
| Upload rejected | Check the file type, multipart field names and size. A photo import allows 64 MiB per original. The image guard limits either side to 30,000 pixels and area to 128 megapixels. Try a smaller copy while retaining the original. |
| Job appears stuck | Read `image-tools jobs get JOB_ID`. Check for Pause, Tonight, a download or an admission message. Use `image-tools jobs watch JOB_ID` to follow that job. |
| No usable model | Check **This computer**, `image-tools models doctor` and `image-tools backends doctor`. A catalog entry may lack weights, a compatible runtime or sufficient memory. No automatic paid service is guaranteed. |
| Safety check unavailable | Restore the required local reviewer or its verified weights. A technical failure blocks release. Changing a feedback label cannot release a file. |
| Send out asks again | Read the current [decision and duties](../reference/permissions.md). Parent files, agreement notes, destination and permissions are checked again. For a legacy result without an origin, open its original or repeat the edit. |
| Request interrupted during a restart | Look up the existing job after startup. Confirm the recorded outcome and any provider charge before resubmitting. |

## Storage is full, read-only or locked

Inspect `image-tools models storage --json` and the [disk reserve](../reference/configuration.md#disk-floor). Ensure the service account can write to the resolved storage volume. Use `image-tools models offload` to preview candidates. Review what must be retained before applying any cleanup.

For a SQLite lock, use lifecycle status and logs to check for overlapping writers or a migration. Preserve the database, WAL and originals. Redirecting the storage root can make an existing library appear empty. Use the [move procedure](../reference/library.md#move-to-another-disk-or-computer) for intentional changes.

## Build or test failure

- For a stale CLI or missing UI dependency, run `make setup`. Keep the UI's `pnpm-workspace.yaml` boundary and use [package governance](../../../../docs/package-governance.md) for dependency changes.
- If `pnpm strings:check` fails in `ui`, run `pnpm strings:gen` there and verify again. If tool declarations changed, run `make capability-gen` from the scenario.
- For an unresolved generated protobuf symbol, first run `make -C packages/proto verify-committed-gen` from the repository root. Regenerate through the owning package only when the verifier confirms drift.
- An isolated startup test needs loopback, free storage and writable temporary directories. Review the failed fixture's logs. Never wipe a user's data directory to repair a test. See [testing](../internal/TESTING.md) and [known issues](../internal/PROBLEMS.md).
