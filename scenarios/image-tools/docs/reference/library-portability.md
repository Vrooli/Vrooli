# Move originals and catalog records between collections

A portable package lets an owner compare two collections and choose how to
merge them. For a replacement computer, follow [library backup and
restore](library.md) to retain picture revisions and other installation state.

## Export a snapshot

Set `source` to the source collection ID. Use the snapshot ID returned by the
first command as `snapshot`. Choose a new directory on a private disk.

```sh
image-tools library data-export-snapshot "$source"
image-tools library data-export-download "$source" "$snapshot" --out photo-export
```

The snapshot fixes the catalog inventory, collection settings and relationships
in one SQLite transaction. It includes Private and Trash. Download verifies
the original size and SHA-256 against that inventory. Losing an original or
changing its contents prevents completion. If an interruption leaves a
`.incomplete.json` marker, run the download again with `--resume true`. It
checks existing files before reusing them.

Keep the whole directory together. `manifest.json` marks a finished version 2
package. `assets.jsonl` lists originals under `photos/` by digest. `metadata/`
holds readable sidecars. `catalog-records.jsonl` carries relationships.
`collection-configuration.json` holds settings for comparison. Files and reports
can reveal names, folder paths, notes and personal images. Deleting a snapshot
with `data-export-delete` removes the saved server inventory only.

## Preview and apply

Use `image-tools library folders "$destination"` to find active folder IDs.
Choose an inbox for original files. Create `mapping.json` outside the package,
with one destination per source folder label found in location records.
A package with no location records needs no `--folder-mappings` flag.

```json
{
  "version": 1,
  "mappings": [
    {
      "source_folder_label": "Camera",
      "destination_folder_id": "33a45c13-9163-404e-bbf3-f463d28bf45c"
    }
  ]
}
```

```sh
image-tools library data-import-preview "$destination" --package photo-export --folder-mappings mapping.json --report preview.jsonl
```

Review `preview.jsonl` before applying. If its first line lacks
`package_fingerprint`, run the preview again with a new report filename. Each asset row reports local
verification and the observed destination. Relationship rows identify missing
references and conflicts. Valid, matching originals can be linked without
another upload. A trashed destination stays in Trash and counts as a conflict.
A new export marks Private and covered originals as private. Applying that
restriction also protects an existing matching original. A package cannot
clear a local restriction. Older packages can lack this field. Make a fresh
export before moving hidden photos.

```sh
image-tools library data-import-apply "$destination" --package photo-export --folder-mappings mapping.json --destination-folder-id "$inbox" --preview-report preview.jsonl --review-conflicts preserve --override-conflicts preserve --report apply.jsonl
```

Use `preserve` to retain local reviews or manual category overrides when values
differ. Use `replace` for the source value. The two choices are independent.
Album membership, named subjects, user tags and mapped locations are additive.
Source model suggestions, historical tags, face and pet regions, metadata
and historical lifecycle state stay as unverified evidence. These records
cannot enable detection, grant consent or change local detector results.
Use `configuration-import` separately to apply settings after comparing them.

## Recover an interrupted run

The first apply report row contains the run ID, written before the first
mutation. Check status before retrying. A live lease lasts five minutes
after its most recent renewal.

```sh
image-tools library data-import-status "$destination" "$run"
image-tools library data-import-assets "$destination" "$run" --after-sequence 0
image-tools library data-import-records "$destination" "$run" --after-sequence 0
```

After expiry, repeat the apply command with `--run-id "$run"` and a **new**
`--report` path. Keep the package, destination, preview, mapping and conflict
choices unchanged. Replaying a committed batch returns its saved outcomes.
If the final reply was lost, a completed status means the run already finished.
Inspect conflict and skipped-record counts even on a completed run. Cancellation
retains committed changes. Use a fresh preview and run for changed input.

## API and regression check

Under `/api/v1/library/libraries/{library_id}`, `POST /data-import-preview`
accepts up to 200 asset identities and up to 200 ordered `records` per request.
Each record carries `record_sequence`, `asset_key`, `kind` and `payload`.
The `relationships` array returns one comparison per row. Older callers can
still send `references` or `authored_values`. The same server decoder checks
raw payloads for preview and `POST /data-import-runs/{run_id}/records`.
Only the client opens local files. Apply checks the package fingerprint and
rechecks originals. The CLI validates the destination, folder choices and
inventory on both the stored run and the returned lease. It checks the
library ID, file size and digest even for a duplicate. The API verifies ownership, lease, size and digest and
commits each batch with its checkpoints.

From `scenarios/image-tools/api`, run the following isolated test. It builds
the CLI, exercises a temporary HTTP server, interrupts the download and loses
one committed reply. It checks recovery, Private and duplicate prevention.
The folder test refuses one file, checks the nonzero exit, verifies a
same-size replacement cannot resume and relinks a moved original.

```sh
go test -tags=image_tools_transfer -count=1 -run '^Test(Portable|FolderCLIResumeAndRelink)' ./internal/library
```
