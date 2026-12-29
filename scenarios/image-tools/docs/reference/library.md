# Photo library

Photos keeps one immutable original for each distinct file in a collection.
Importing the same bytes from a second folder adds a location. Replacing a file
at the same path creates another picture and preserves the first one. The new
picture records the earlier asset ID in `replaces_asset_id`. Edits remain in
the picture's revision history. The first finished picture made in Studio joins
Photos automatically.

## Bring pictures in

Use **Choose files** on the welcome page to copy photos or videos into the
library. In Photos, you can also drop files on the gallery. Leave this tab
open until the transfer finishes. The progress strip shows files checked
against the number selected. If the connection fails, open the list of missed
files. **Retry missed files** sends just those files with their original dates
and albums. If you stop an upload, **Resume import** also includes files that
never started. After closing the tab, select the source files again.
The library recognizes existing copies.

A computer running Image Tools can also read explicitly configured local folders. To
allow that access, set `IMAGE_TOOLS_LIBRARY_SOURCES` in the application's
environment to a JSON map of labels and absolute folder paths.

```json
{"Camera":"/mnt/photos/camera","Immich":"/mnt/photos/immich/library"}
```

Only the home owner can access these sources. The API lists opaque IDs and
labels. Requests select an ID. The importer confines reads to its configured
root, skips symlinks and never writes into that folder. A scan of an Immich
tree skips thumbnails, transcoded copies, profiles and backups. Choose the
originals directory, preferably mounted read-only. This reads files without
using Immich's database or importing its account permissions.

| Source | What survives a restart |
| --- | --- |
| Browser or CLI file | Each acknowledged original, its locations and collection metadata |
| CLI folder import | The leased manifest and the outcome of each candidate. Resume with the same manifest and run ID. |
| Configured folder | Discovery and per-path progress. The server resumes queued and running jobs automatically. |
| Google Photos | Select an extracted Takeout folder. The importer reads `photoTakenTime.timestamp` from adjacent `.json` or `.supplemental-metadata.json` files. Album names come from `metadata.json` or the containing folder, excluding automatic year folders. |
| Phone | Pair on the existing home connection. A one-use token expires after ten minutes. The receiving endpoint accepts one multipart upload of up to 512 MiB total. |

Configured imports keep a snapshot of folder settings when the job starts.
The snapshot governs depth, inclusion and exclusion patterns, accepted media
formats, hierarchy, metadata extraction and default tags. The API counts
duplicates and excluded files in `skipped`. The `excluded` subset lets Photos
report files kept out by folder rules separately. With hierarchy disabled a short suffix
keeps similar filenames distinct. The CLI refuses a folder containing a
symlink to avoid reporting a partial comparison.

For a phone on the same protected connection, open **My phone** and show
the code on the computer. Scan it on the phone. The upload page reports new
pictures, duplicates and the names of missed files. A code allows a single
transfer. If a reply is lost, check Photos on the computer before issuing
a new code. If you already have the library open on the phone, **Choose
files** also works directly.

Each leased upload commits the picture, location, outcome and audit record
together. A retry after a lost response returns the original receipt as a
duplicate. Even without a client digest, that path in that manifest stays
bound to the first committed bytes. A changed file needs a new scan. An
invalid retry leaves the earlier failure and its repair instructions intact.
An expired writer must reacquire the lease before sending a file.

For an automated folder import, check the exit status and keep the run ID.
A failed file makes the command exit nonzero after it saves progress. A skip
or delayed category suggestion leaves the import successful. On resume, every
manifest path must appear exactly once across the server’s pages before the
CLI requests a lease. If the folder, file size or hash differs, inspect the
source before retrying. [CLI examples](cli-commands.md) cover transfer and relink.

Keep a copy to retain the original even if a disk or another app changes it.
With `keep_copy=false`, the file stays at its source. Reads verify its SHA-256.
A moved, disconnected or replaced file returns HTTP 410. Reconnect the source
or import the same bytes as a copy to repair it. A linked file that was
overwritten before backup cannot be reconstructed from its preview.

New collections use basic metadata extraction. An explicitly supplied date
wins, followed by the capture date, file modification time and import time.
The collection timezone resolves camera times without an offset. Background
date extraction respects the selection made at import. Increasing the default
later cannot authorize reading an opted-out photo. The basic fields exclude
GPS and serial numbers. Descriptive extraction accepts only titles, descriptions,
headlines and keywords from the recognized XMP and IPTC namespaces.

Supported
movie containers include MP4, MOV and WebM when local FFmpeg and FFprobe are
available. Each uploaded original is limited to 64 MiB. Decoded image geometry
is limited to 128 megapixels and 30,000 pixels on either side.

## Browse, search and organize

Use **Filter** to narrow Photos by favourites, star rating, year and media
type. A search keeps these choices when you open a picture and return.
On a phone, find **Filter** under **More**. A saved search applies the
same criteria to the cover and the pictures in the album.

The paths below are relative to `/api/v1/library/libraries/{library_id}`.
The server determines the owner. Start with `GET /api/v1/library/libraries`
and select a collection ID.

| Request | Result or payload |
| --- | --- |
| `GET /assets?sort=capture_desc&limit=120` | `assets` and `next_cursor`. Pass the cursor with the same filters. The maximum page size is 200. |
| `GET /assets?preview=true` | An optional `preview` data URL for each eligible indexed picture. Each JPEG is at most 24 pixels on either side and 1 KiB before encoding. An unindexed row never waits for an original decode. |
| `GET /assets?q=Kofi+at+the+beach` | Matches indexed filenames, folders, album titles, names, notes, tags, categories, extracted metadata, recognized text and objects. Month names, years, “last summer” and “made here” are also recognized. |
| `GET /assets?year=2025&month=7&media_kind=video` | Filters by capture date and media. Additional filters include `album_id`, `subject_id`, `favorite` and `state` (active, private or trash). |
| `GET /assets/{id}/details` | Includes `capture_time_utc`, `private`, `cover`, `origin`, any selected completed `result_ref` and `trashed_at` for items in Trash. |
| `GET /assets/{id}` | Original bytes, with byte ranges for movie playback |
| `GET /assets/{id}/thumbnail` | A cached JPEG up to 320 pixels per side. A miss renders one oriented preview or extracts a video frame. |
| `POST /assets/export` | Owner ZIP of 1–200 originals selected by `asset_ids`, with sidecars and a manifest. The server checks sizes and hashes before responding. |
| `PUT /face-policy` or `PUT /pet-policy` | Supply exactly one boolean, `{"face_detection_enabled":true}` or `{"pet_detection_enabled":true}`. An explicit false removes the regions and links. |
| `GET /summary` | Active, private, trashed, video and favorite counts plus original bytes |
| `GET /albums` and `GET /subjects` | Names, visible member counts and an eligible cover ID |
| `PUT /subjects/{id}/cover` | Choose an assigned photo with `{"asset_id":"…","region":{"x":0.2,"y":0.1,"width":0.4,"height":0.5}}`. The optional crop uses normalized, display-oriented coordinates. Clear the choice with `{"asset_id":""}`. |
| `PUT /subjects/{id}` | Rename with `{"label":"Sam"}`. `DELETE` forgets the subject and linked regions. |
| `PATCH /assets/review/batch` | Supply 1–200 unique `asset_ids` and any of `favorite`, `rating`, `note` and `review_state`. The operation changes the supplied fields together and preserves the others on each photo. A false flag, zero rating or empty note clears the corresponding value. |
| `PUT /assets/{id}/private` | Set `{"private":true}` to move a picture to Private. An enforced restriction prevents making it public again. |
| `POST /assets/{id}/trash` or `POST /assets/{id}/restore` | Move a picture to trash or restore it to its previous visibility |
| `DELETE /trash` | Permanently delete trashed catalog entries. The server retries incomplete file deletion after restart. Linked source files stay untouched. |
| `GET /tidy` | Returns cursor pages of candidate groups with equal perceptual hashes or low sharpness. Review suggestions before deleting anything. |
| `POST /import` | Multipart `file`, `source_folder_id`, `relative_path` and optional `source_modified_at`, `capture_time_utc` and `album`. Existing manifest and package leases remain supported. |
| `GET /sources` and `POST /sources` | List configured roots or start with `{"id":"…","kind":"folder","keep_copy":true}`. Allowed kinds are `folder`, `immich` and `takeout`. |
| `GET /sources/{job_id}` | Returns `status`, `imported`, `skipped`, `excluded`, `failed` and `pending` |
| `POST /pair` and `POST /pair/import` | Issue a token, then send multipart `token` and repeated `file` entries. Check the returned `imported`, `skipped` and `failed` counts and the filenames in `missed`. |

People and pets use the first assigned eligible photo unless the owner chooses
another. The response supplies `cover_asset_id` and, when available,
`cover_region` from a manual crop or a linked face or animal detection.
A hidden photo falls back to the earliest visible one. Backup preserves the
chosen photo and excludes crop geometry.

Emptying Trash removes saved revisions associated with deleted pictures and
retires their original and preview files. Originals or restored edits still
used by a different picture or saved tool remain until their last reference
is removed. A running render blocks permanent deletion.

Guest access allows only active photos and albums. The API removes subject
names, paths, notes, original references and edit history. Private and covered
pictures are excluded from lists, counts, thumbnails and direct reads. Guest
views of an image are metadata-free JPEGs. A video supplies a still frame.
Face indexing starts disabled. Names and associations are owner decisions.
Forgetting a person removes their regions, cancels queued face analysis for
those pictures, rejects late results and invalidates saved export snapshots
for that collection. Existing ZIP downloads remain under the owner's control
and must be managed separately.

## See what remains to be indexed

Set `library` to the collection ID. The first two commands inspect its
progress. Choose a control command only when you want to change the worker's state.

```sh
image-tools library summary "$library"
image-tools library analysis "$library"
image-tools library analysis-control "$library" pause
image-tools library analysis-control "$library" resume
image-tools library analysis-control "$library" retry
```

The matching API is `GET /analysis` or `POST /analysis` with an `action`.
Each entry in `breakdown` reports a version, state, count and any failure
reason. One worker handles previews, safety checks, dates, similarity and
sharpness, words, faces and objects. It starts with newer pictures, yields
to foreground jobs and recovers interrupted observations after restart.
A missing local model leaves work unavailable. Install the model through
This computer and use retry. Background observations never opt into paid
processing. Search updates as each observation commits. Pause prevents
further claims, including work a worker selected before the pause. An
observation that is already running can finish.

## Choose what to export

Open **Send out** in the viewer or Studio to save a separate file. The
default is a full-size PNG that keeps transparent pixels. **To share**
limits the long edge to 2,048 pixels. **Custom size** lets you choose a
shorter long edge and keeps the proportions. For square posts and fixed
paper sizes, check the centre crop in the preview.

Choose PNG, JPEG or WebP under **Format**. JPEG fills transparent areas
with white. Check the dimensions and intended use, then save the picture.
**Copy** uses PNG. **Share** opens your device’s share sheet. If preparation
takes a while, tap **Share now** when the file is ready. These actions
appear on devices that support them.

Downloads and shares use a neutral filename such as `picture.png` to keep
the source name and prompt private. The server checks each export again at
delivery. You can cancel preparation. Once the download starts, follow it
in the browser’s downloads list.

Use a selection ZIP when you need the originals and their catalog notes.
It can include camera metadata, source locations, names and detected regions.
Keep it private. The limits are 128 MiB of originals, 5,000 source locations
and an 8 MiB manifest. If an original is missing or changed, reconnect or
repair it before trying again. The audit records an accepted request. The CLI
verifies the collection ID, selected photos, sidecars, byte counts and
checksums before reporting success. Choose a new destination for each export.

```bash
image-tools library export "$library" --asset-ids "$first,$second" --out selection.zip
image-tools library configuration-export "$library" --out settings.json
```

A resumable v2 data package transfers catalog records and media to another
collection. New packages carry the Private flag and can only add that
restriction on import. Older packages lack this field. Re-export hidden
pictures from the source before moving them. Follow the [portable transfer
guide](library-portability.md) to preview, apply or resume a merge. A full backup also carries
editing history and requires an empty destination.

## Move to another disk or computer

In **Settings**, open **Take everything with you** and choose **Download
library**. Wait for the browser to finish saving the ZIP. On a fresh
installation, **Restore library** on the welcome page opens the same controls.
If you have photos here already, choose the ZIP, turn on **Restore to a new
library** and give the copy a name. The new library appears in **Settings**
under **Photo libraries**. To switch, select a library and choose **Open Photos**.
If a transfer stalls, **Stop waiting** ends the request from this tab. The
server may already have saved the changes. Check **Photos** and **Settings**
before retrying. After a failed restore, reuse the empty destination.
A settings JSON file merges preferences separately. You can choose
whether to include detection settings for that file.

To move a library through the API, follow these steps.

1. Connect any disks holding linked originals. Download `GET /backup` to
   the destination disk. Keep the ZIP private. It includes private and
   trashed originals as well as active media.
2. On the receiving installation, create or select an empty library. Send
   the archive as the raw body of `POST /restore` with the media type
   `application/zip`. A populated destination returns HTTP 409.
3. Compare `assets`, `albums`, `subjects` and `steps` in the response.
   Check an edited picture and its original before retiring the source.

The ZIP stores versioned catalog records, originals and referenced render
bytes. It preserves album membership, reviews, tags, subject names, selected
revisions, annotations and saved tools. Linked originals become owned copies.
Restoration verifies digests and media limits and rebuilds the search index.
It does not execute SQL from the archive or restore access codes, grants,
model installations, running jobs or biometric observations. Restored edits
can be reviewed. An export that depends on a missing approval or provenance
record needs a fresh decision. The destination needs room for a temporary ZIP
and the restored originals.

Restore checks every member before publishing the catalog. It rejects edit
cycles, missing parents and revisions attached to a different picture.
Matching originals already present on the destination are reused. When
other libraries or saved edits exist here, the restored catalog receives
independent IDs. References inside edits and saved searches follow those IDs.
A duplicate saved tool gets a suffix on its internal name so the existing
tool keeps its links. A failed
or interrupted write leaves a durable cleanup request for newly created
files. On startup, cleanup checks live references again before removing
anything. After a failed restore, reopen the empty destination and retry
with the complete ZIP. The private archive workspace closes with the process.

## Storage and verification

The scenario's data root contains `image-tools.db` and `blobs/library`.
API Core's `database/sqlite.Snapshot` copies a legacy catalog through
SQLite's online backup interface, including committed WAL pages. An
existing destination takes precedence. The writer uses full synchronous
commits and secure deletion for ordinary tables. The read pool sees
committed changes through the same WAL and refuses writes.
The previous database remains in place as a recovery copy. It can still
contain old names or regions. Manage it with the same care as a downloaded
archive. File and directory syncs protect managed originals.
Regenerable previews use atomic cache
replacement. Changing storage placement must include the entire declared
data root.

Folder comparison, leased upload and local folder discovery use the same
`photo_ingest` and `photo_ingest_item` records. Package manifests track
portable records separately. The previous thumbnail and metadata run
snapshots are replaced by versioned `photo_analysis` entries. Search uses
a transactionally maintained SQLite FTS5 index.

Run the following checks from `scenarios/image-tools`. They create synthetic
media and isolated catalogs. The browser fixture needs several GiB of free
temporary space.

```sh
(cd api && go test ./internal/library ./internal/database ./internal/storage)
make library-benchmark
make library-scale-fixture
IMAGE_TOOLS_TEST_SCRIPT=../scripts/browser/photo_transfers.py make browser-test
make browser-scale
make library-recovery
(cd cli && go test ./domains/library)
```

The benchmark measures the first and second pages, a selective text search
and summary counts. The fixture check verifies 200,000 distinct JPEG files
and their catalog, including thumbnail reads. Browser scrolling is a separate
measurement. The recovery check imports 30,000 JPEG files and kills the worker
after half of them are visible. It restarts the worker, creates a ZIP, restores
into a fresh library, and compares every original digest. A second child
exits during restore after the first original is written. Reopening must
yield an empty catalog. Cleanup runs twice and a retry restores all files.
Go's temporary directory holds the files by default. Memory-backed storage
tests process interruption only.

The scale fixture writes a small JPEG and its MIME metadata through the same
cache writer as the service. A missing sidecar is a miss. The browser checks
previews in the served pages as well as the visible grid, so a fast disk cannot
mask an empty index. Set `IMAGE_TOOLS_COLD=1` to measure uncached reads
separately. Both modes require a full thumbnail in under a second and a
decoded image in view throughout the scroll.
