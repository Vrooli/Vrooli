# Corpus document import and preview

The training intake screen imports local documents into a corpus without
granting training permission. The browser reads Markdown/text/JSONL locally,
sends Word and PDF files through the existing `POST /api/v1/formats/import`
boundary, and extracts EPUB archives in the browser with bounded ZIP safety.
No format extraction simulates success or bypasses the server preview.

## Accepted inputs and boundaries

| Input | Path | Boundaries |
| --- | --- | --- |
| `.txt`, `.md`, `.markdown` | Local UTF-8 decode | Fatal UTF-8, no NUL bytes, nonempty text, paragraph breaks preserved |
| `.jsonl` | Existing row reader | One JSON object per line with `sourceKind`, `sourceId`, `text`; imported grants are cleared |
| `.doc`, `.docx`, `.pdf` | `formats/import` | Under 20 MB per file, server extraction only, paragraph breaks from the service text; headers, footers, layout, images and comments are omitted |
| `.epub` | Browser ZIP reader | Under 20 MB, at most 512 entries, at most 20 MB total uncompressed, stored or deflate entries only, no encryption, ZIP64, traversal, duplicates or absolute paths; spine order only, scripts/styles/navigation ignored |
| Selection | Pre-upload check | Under 64 MB total and under 950 KB per generated row; larger documents must be split at paragraph boundaries |

Word/PDF failures show the service's extraction error (for example scanned PDFs
with no editable text). EPUB failures are distinct: unreadable archive,
unsafe archive, unsupported compression and empty spine.

## Rights before saving

Every imported copy starts excluded with `localInference: false`. Before any
chunk is staged, the writer must choose an explicit declaration:

- **My own work** requires attribution (`authorId`).
- **Explicit permission** requires attribution and reviewable evidence.
- **Unknown — keep excluded** records unknown rights and keeps the copy out of
  training, local inference and builds.

Changing files or the declaration discards the previous preview so stale rows
cannot be committed. The commit uses the reviewed preview digest and the current
corpus revision.

## Preview issues

After the server preview, the screen shows server row findings attached to the
exact input row, source file and excerpt. Local review findings are also
measured against the same rows and show both excerpts for:

- repeated `sourceKind` + `sourceId` IDs;
- identical normalized text in two rows;
- shared paragraphs of at least 48 characters across rows;
- related `threadId` rows assigned contradictory `train` and `holdout` sides.

Server validation issues keep the existing skip-invalid confirmation. Local
review warnings are shown for the writer's decision and do not invent a server
approval; every row still starts excluded for later sample review.

## Operator checks

From `scenarios/prose-studio/ui`, run the focused UI tests:

```sh
pnpm exec vitest run src/v5/training/importPreview.test.ts \
  src/v5/training/importDocuments.test.ts src/v5/training/epub.test.ts \
  src/v5/training/ImportFiles.test.tsx src/v5/training/Transfer.test.tsx
```

Then run type-check and lint in the UI workspace. For an actual document check,
open a corpus, choose the DOCX, PDF, EPUB and Markdown files, declare rights,
preview, inspect row-addressable issues and commit only the reviewed digest.
No GPU, account, network transfer or training run is started by an import.
