# Writing desk storage and recovery

The desk shares the scenario's local SQLite store. One installation owns one private library. The API chooses the local owner for every desk operation. Clients cannot select another owner by sending a header or a JSON field. Keep unrelated tenants on isolated installations.

## Rehearse an upgrade

Create a consistent SQLite online backup using the configured scenario storage path. Keep it inside private storage with restricted permissions. Copying a running database file alone can omit its write-ahead log.

From `scenarios/prose-studio`, run the following against a **pre-desk** or **already upgraded** backup. The storage owner defaults to the current installation’s `outreach` entry. Pass `--owner /absolute/path/to/outreach` when restoring a different installation.

```sh
python3 scripts/rehearse_desk.py --backup /absolute/path/to/pre-desk-backup.db
python3 -m unittest scripts/test_rehearse_desk.py
```

The rehearsal reads the supplied backup and review owner. All writes happen in private temporary directories. Allow enough free space for three database copies, the replayed manuscripts and two copies of the review owner. Run it while the review owner is quiet. A concurrent change fails verification.

1. The migration test applies the additive schema twice and compares every pre-existing table by column names, row counts and row hashes before and after, plus digests of stored text and classic source payloads. On a pre-desk backup it requires every projected piece to equal its source by SHA-256. On an already upgraded backup it allows legitimate edits only when the classic source remains in that piece’s saved versions, checks every first draft against its classic source, and keeps draft and committed-section coverage checks. Archived projects and archived showcase entries remain covered. A separate test interrupts backfill, resumes it, and checks that a newly saved revision stays with the correct parent and draft number.
2. The rollback test adds an edited draft with a source, private note and final read, a cut passage, a blank draft and an archived project. It closes the staging database, saves a checkpoint, then replays **all nonblank working copies** into classic manual saves on the disposable branch. It checks each result through the classic run reader. Blank drafts stay in the checkpoint because manual save requires text. This branch is discarded after the test.
3. A fresh restore from the post-edit checkpoint must pass SQLite integrity checks and match the full set of table fingerprints before and after schema setup and projection. The test reads back the edited draft, its source and private note. A copy of each review file must match the original byte for byte. The shared reader checks the restored owner, including verified copy, flag and open-finding counts. The isolated operator-verdict fixture confirms that a missing judgement fails recovery.
4. Tests print counts and timings. The procedure performs no live database swap, publication, external requests or review decisions on real records.

To check browser routing independently, install the scenario UI dependencies and use Python Playwright with Chromium. Set `CHROMIUM_BIN` if the browser executable is outside Playwright’s default installation.

```sh
python3 scripts/check_classic.py
```

This builds with `VITE_PROSE_DESK=off` and starts the loopback test fixture against a disposable store. It saves a local draft, reloads the landing page, opens the draft through **Recent writing** and verifies that the browser used classic history. The script closes the browser and server. Deep links to the desk remain available while the classic landing page is active.

The first project listing or search reconciles completed writing runs in batches of 64 against a high-water mark. The batch and its completion markers commit together. A later read picks up interrupted batches and runs that completed out of order. Each draft maps once by run ID and one-based draft number. Only explicit ancestry can group runs. Preview, showcase and editorial proposal runs stay off the shelf. A broken or cyclic link leaves the draft unfiled. Check diagnostics without reading any manuscript text.

```sql
SELECT version FROM desk_schema;
SELECT kind, count(*) FROM desk_origins WHERE owner='local' GROUP BY kind;
SELECT reason, count(*) FROM desk_projection_issues WHERE owner='local' GROUP BY reason;
```

Committed document sections appear in source order. Recommitting a section adds an alternative saved version to the same piece. The writer can compare and restore it without losing working edits. Uncommitted sections and session variations remain available in their original tools. Sources, ratings, job facts and external verdicts stay with their owners.

## Replay the desk in isolation

Run from the scenario directory with the UI dependencies installed, Python Playwright, requests and Chromium. The fixture starts the Go handlers on a private loopback port and uses a temporary database and a deterministic text provider. The requests use synthetic authors and writing. The browser can read installed service availability. No account, paid worker, shared tab or provider credential is needed.

```sh
out=$(mktemp -d)
(cd ui && pnpm build --outDir "$out/dist" --emptyOutDir)
python3 scripts/check_studio.py "$out/dist" "$out/desktop-and-mobile" --record
python3 scripts/check_studio.py "$out/dist" "$out/experience" --experience
python3 scripts/check_editor.py "$out/dist"
```

Omit `--record` to run with fewer samples and capture screenshots only. Keep the output separate from the installed build. The first check confirms the text of a selective edit, an earlier version after restoration, the downloaded file and a reload with storage denied. The second checks experience bindings. The third checks a local generation request, its source and review state, and keyboard focus. These tests do not verify live inference or settlement.

## Recover from a failed save

- A 428 response requires a current generation. Read the piece or project and send its quoted ETag in `If-Match`.
- A 412 response includes the current copy and a comparison path. Preserve the editor buffer or download a copy, then review the difference before retrying.
- Reuse an `Idempotency-Key` only for the same payload, path and original generation. A changed payload returns 409. Use a new key after comparing and editing.
- A private final read records a version of the selected piece. Further changes to text, title, format, brief, situation, voice or source reopen it. Open notes survive the review.

## Return to the classic interface

Preserve a fresh backup including all desk writes. Build the UI with `VITE_PROSE_DESK=off` to restore the classic landing page. Keep the expanded database and API. Use the latest store for continued work. The rehearsal branch contains intentionally duplicated clean copies and must stay isolated. For individual drafts needed in classic history, freeze a clean copy with `prose-studio write desk handback`, then use the manual save operation with the returned text. It creates a separate run. Notes and saved versions remain private on the original piece. Re-enable the desk to resume them. Replacing the active store with an old snapshot would discard later work.

## Return edits to the original draft

Schema 2 adds private return destinations and operation receipts. Upgrade Content Desk before using linked drafts. Prose Studio uses local scenario discovery to call the Content Desk artifacts service. It cannot submit a release through this integration.

1. In **New → Import**, expand **Open a linked Content Desk draft**. Paste a draft ID, check its current text and revision, and choose **Open private copy**. The route `/new?mode=import&draftId=<id>` can prefill this field. Opening an uploaded JSON file creates an independent copy with no replacement authority.
2. Review the working copy. In **Export clean copy**, choose the individual piece and inspect its destination. Check the replacement box and press **Return edited text**. This sends the saved reader text, draft and base revision IDs, source hash and an operation key. Notes, prompts, evidence, title changes and version history stay in Prose Studio. Content Desk preserves the draft’s own format and withdraws outdated review and approval on a body change.
3. If the original changed, open its latest revision as a separate copy or download your working text independently. If confirmation was interrupted, retry the same text with the same source revision. The owner replays the saved revision receipt. No automatic retry transmits private edits.
4. For a committed document section, the same action creates a derived candidate in the document service, preserves the earlier candidate, and rebuilds ordered text. The document returns to draft. Reassemble it before relying on coherence, grounding or generation totals. Returning a whole project to a single source is unavailable.

The API prefix is `/api/v1/studio`. GET `content-desk/{id}` reads the current revision. POST the exact returned `target` object to that path to open it. GET `pieces/{id}/destination` reads the server-owned binding. POST `{"target": <binding>, "consent": true}` to `pieces/{id}/return` with the quoted working generation in `If-Match`. A stale working generation returns 412. A mismatched original returns 409. Content Desk’s guarded `UpdateDraftBody` checks both revision and body digest inside the revision transaction. The legacy ID field stays empty so older servers cannot treat this as an unconditional edit.

From the repository root, verify both sides in disposable storage.

```sh
go -C scenarios/content-desk/api test -count=1 -run TestGuardedDraftReturn ./handlers/artifacts
go -C scenarios/prose-studio/api test -count=1 -run 'TestDesk(Content|Section)Return' ./internal/prose
```
