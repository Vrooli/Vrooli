# External-writing draft review

This opt-in local loop lets an editor or outside writer work on the sixteen
source-backed audience assignments and then run the same untouched audience
checks over the returned drafts. It makes no network, model, shell or
third-party requests. Everything happens in the local Go test process and the
directories you name.

The implementation is
[`api/internal/prose/audience_external_test.go`](../../api/internal/prose/audience_external_test.go).
It loads the existing cases under `testdata/audience/cases/`, validates them
with the existing fixture validator, and scores each draft with the existing
`validateAudienceDraft` function. No case, validator or frozen regression is
modified by this loop.

## 1. Export standalone assignments

Choose a directory that does not exist or is empty. The command refuses to
overwrite files or write into a non-empty directory, creates the directory with
mode `0700`, and writes sixteen files with mode `0600` named `<id>.txt`.

```sh
cd scenarios/prose-studio/api
PROSE_AUDIENCE_EXTERNAL_EXPORT_DIR="/absolute/path/to/assignments" \
go test -count=1 -run '^TestAudienceExternalWriting$' ./internal/prose
```

Each file contains only:

- `Audience:`
- `Medium:`
- `Assignment:` (the case message)
- `Evidence:` with each repository path and excerpt

The files omit case requirements, counts, forbidden patterns, expected answers,
model identity, and secret or configuration data. Send the files through
whatever channel you choose; this loop does not send or upload anything.

## 2. Import and score drafts

Put exactly sixteen UTF-8 Markdown files named `<id>.md` in a separate import
directory. Every expected ID must be present, nonempty after trimming
whitespace, and there must be no extra `.md` files. The import fails before
writing outputs if a file is missing, empty, invalid UTF-8, or unexpected.

Choose another directory that does not exist or is empty for the outputs. The
command also refuses to overwrite existing work there.

```sh
cd scenarios/prose-studio/api
PROSE_AUDIENCE_EXTERNAL_IMPORT_DIR="/absolute/path/to/drafts" \
PROSE_AUDIENCE_EXTERNAL_OUT_DIR="/absolute/path/to/review" \
go test -count=1 -run '^TestAudienceExternalWriting$' ./internal/prose
```

The import directory must contain these exact filenames:

| Case ID | Medium |
| --- | --- |
| `social-post-preview-refresh.md` | long X post |
| `social-post-restore-versions.md` | compact X post |
| `ai-ugc-web-console-browser-approval.md` | 15-second vertical script |
| `ai-ugc-rewrite-decline.md` | 20-second vertical script |
| `hooks-web-console-file-editor.md` | two hooks with reveals |
| `hooks-prose-plan-audit.md` | two hooks with reveals |
| `launch-video-web-console-editor.md` | 20-second product film |
| `launch-video-browser-share.md` | 15-second product film |
| `directory-page-web-console-previews.md` | three-entry comparison |
| `directory-page-shipped-surfaces.md` | three-surface directory |
| `email-manuscript-timeout.md` | support email |
| `email-desk-rehearsal-upgrade.md` | maintainer email |
| `reddit-restart-operation-id.md` | Reddit self-post |
| `social-test-genie-attachment.md` | compact social post |
| `technical-blog-resume-manuscript.md` | ~500-word article |
| `technical-blog-browser-consent.md` | ~500-word article |

Two `0600` files are written inside the `0700` output directory:

- `audience-external-report.json` — private review report. It uses the neutral
  label `"external"`, records each draft's text, character and word counts,
  evidence paths and excerpts, and an `evaluatorStatus` of `"passed"` or
  `"rejected"` with the exact rejection reasons returned by the validator. It
  contains no model or gateway identity.
- `audience-external.prose.json` — portable project file matching
  `ui/src/v5/library/projectFile.ts` (`prose-studio/project-v1`). Each piece
  carries the draft `text`, the assignment `brief`, the evidence excerpt and
  paths in `source`, the case's original `situation` as its `format` (for
  example `social-post`, `ai-ugc`, `hooks`, `launch-video`, `directory-page`,
  `email` or `technical-article`), and a human-readable title rather than a
  slug. It contains no evaluator status, no `ready` field and no extra project
  fields. Import it from the Library with **Import Studio project**.

The test exits nonzero when any draft is rejected, but the report and project
file are still written first so you can inspect every reason. Each rejection
names the specific failed check (for example `too short`, `missing requirement:
…`, or a forbidden invented claim). A passed `evaluatorStatus` only means the
local audience checks accepted that text; it does not mark the piece or project
ready in Prose Studio.

## Offline tests

The loop's own tests cover export contents, no-overwrite behavior, missing,
empty and unexpected imports, exact project schema, original situation
formats, professional titles, and saving a report for rejected drafts:

```sh
cd scenarios/prose-studio/api
go test -count=1 -run '^TestAudienceExternal' ./internal/prose
```

## Review limitations

- This is a deterministic check of the sixteen fixed acceptance briefs, not a
  human quality score, style review or general writing evaluator.
- The checks only cover the configured source fidelity, required behavior,
  length, timing, spoken-word, medium and forbidden-claim rules. Passing does
  not prove accuracy, originality, audience fit or publishable quality.
- Imported drafts are trimmed at the ends before scoring and saving. Internal
  whitespace and text are preserved as written.
- There is no model generation, blind-randomization, or independence claim.
  Assignment files include the public repository excerpts needed for the task,
  and the output report contains the full draft text, so treat the output
  directory as private.
- The project file is portable but not a full Prose Studio backup: it contains
  only titles, formats, text, briefs and source notes, with no history,
  comments, settings or readiness state.
