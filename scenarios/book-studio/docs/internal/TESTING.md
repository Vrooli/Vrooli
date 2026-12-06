# Testing — Book Studio

## Shared guidance

- [Test authoring standard](/docs/testing/UNIT-TEST-AUTHORING.md): boundaries,
  fixtures, and independently justified expectations.
- [Execution and validation scope](/docs/TESTING.md): focused checks and Test Genie.
- [Shared harness recipes](/scenarios/template-manager/docs/internal/TESTING-RECIPES.md): API, UI, CLI,
  cancellation, workflow replay, and coverage configuration.

The recipes describe template mechanics. This guide owns local behavior, test
prerequisites, fixtures, and exceptions; local test sources and configuration
identify the helpers and gates this scenario currently uses.

## Scenario-specific testing

From the scenario directory, run the focused repository checks with
`PYTHONPATH=api/src python3 -m unittest discover -s api/tests`. The
[edition review tests](../../api/tests/test_edition_review.py) generate editable
and fixed-layout packages in a temporary directory. They exercise invalid imports,
proof corruption, anchored note isolation, and interrupted writes. The test
requires only Python 3.11 or later. Authenticated transport and lifecycle restart
still need scenario-level evidence.

From `api/`, set `BOOK_STUDIO_FIXTURES` to the private run directory containing
`studio-intake-fixtures.json` and run `GOWORK=off go test ./...`. The
[HTTP fixture replay](../../api/review_integration_test.go) uses the real Go
handler, shared local-session provider, Python worker, and exact planner and
picture-book proofs. It restarts the isolated HTTP server and checks both
histories and all four downloads. The optional rendered revision replay uses
Poppler’s `pdftotext` to check the replacement in the downloaded PDF.
To include the actual browser, build the UI
with `pnpm --dir ../ui build` and set `BOOK_STUDIO_BROWSER_DIST=../ui/dist`
before the Go test. This extension uses a local Chrome installation and Python
Playwright. It checks anonymous denial, notes on both formats, mobile viewport
width, and all four exact downloads through the same HTTP server. Managed
provider configuration and physical-device behavior still need separate evidence.

For the publisher download replay, set `BOOK_STUDIO_PUBLISHER_MANIFEST` to
the exact retained publisher manifest and `BOOK_STUDIO_CLI` to the installed
CLI. With `BOOK_STUDIO_PUBLISHER_ARCHIVE` set to the trusted offline ZIP, the
CLI and optional browser download each verify the complete archive hash.
The browser also checks every manifest member, including any bound cover and
learner sample.

For the promotion replay, add the retained planner revision and its synthetic
originating note from the private research run. Run from `api/` with
`BOOK_STUDIO_FIXTURES` already set.

```bash
export BOOK_STUDIO_BROWSER_DIST=../ui/dist
revision_fixture="$BOOK_STUDIO_FIXTURES/studio-review/note-backed-revision"
export BOOK_STUDIO_REVISION_MANIFEST="$revision_fixture/0.7.7/manifest.json"
export BOOK_STUDIO_REVISION_NOTE="$revision_fixture/originating-synthetic-note.json"
GOWORK=off go test -count=1 -run TestRetainedEditionsOverAuthenticatedHTTP -v
```

To build the production UI and run the same replay with a fresh rendered
revision, run this from the scenario directory. Pass the retained fixture
directory and the installed renderer configuration.

```bash
bash api/tests/replay_planner_revision.sh "$BOOK_STUDIO_FIXTURES" /path/to/renderer.json
```

The replay first checks that the API rejects the revision before the originating
note is seeded. Chrome then opens the exact base, cancels once, confirms the
revision, and reloads to verify the new current edition. All writes are scoped
to the test's temporary edition store.

## Binary startup

`api/main_e2e_test.go` uses `api-core/boottest` to build this API, verify its
health identity in isolated storage, and check shutdown. Keep the expected
service name in the scenario test. Shared process machinery and failure
regressions live in `packages/api-core/boottest`; see its package README section
for configuration and evidence limits. The existing E2E gate runs this test.

## Verify a downloaded draft for rendering

From `api/`, use the edition store that supplied the originating note. The
verification command emits the manuscript JSON consumed by the shared renderer.

```bash
PYTHONPATH=src python3 -m book_studio.revision --store-dir "$BOOK_STUDIO_EDITION_STORE" \
  --render-source chapter-draft.json > source.json
```

Check the command exit status before passing the output to the renderer. It
checks the base source hash, resolves the note's retained block, and reconstructs
the single allowed text replacement. Changes outside that block cause it to
exit with an error and emit no manuscript.

A paragraph can have a separate `epub_text` projection with linked text. The
note-backed draft replaces the paragraph’s `text` field. For such a paragraph,
check the change in the print proof and verify the EPUB projection and its
links separately. Paragraphs that share text across formats should show the
replacement in both proofs.

To stage the verified draft with the shared renderer, point
`BOOK_RENDERER_DIR` at the trusted research Studio adapter directory.
Use a fresh output root and a revision version distinct from the base.

```bash
PYTHONPATH=src python3 -m book_studio.render_draft chapter-draft.json \
  --store-dir "$BOOK_STUDIO_EDITION_STORE" --renderer-dir "$BOOK_RENDERER_DIR" \
  --version "$REVISION_VERSION" --output "$OUTPUT_ROOT/$REVISION_VERSION"
python3 "$BOOK_RENDERER_DIR/export_revision.py" "$OUTPUT_ROOT/$REVISION_VERSION" \
  --output "$OUTPUT_ROOT/proofs" --version "$REVISION_VERSION" --format trade \
  --print-locators --epub-chapters --epubcheck "$EPUBCHECK_JAR"
```

The preview command verifies the base edition and its renderer configuration.
The shared exporter independently checks preview identity before exposing the
proof files. This replay uses a local toolchain and writes to the chosen output
root.

Bring the freshly exported trade package back into the review catalog with the
same draft and edition store. The renderer importer verifies the package and
builds its PDF page map. Book Studio then checks the manuscript against the
note-backed draft and retains the origin in the imported manifest.

```bash
PYTHONPATH=src python3 -m book_studio.intake_revision chapter-draft.json \
  "$OUTPUT_ROOT/proofs/$BOOK_ID/$REVISION_VERSION/trade" \
  --store-dir "$BOOK_STUDIO_EDITION_STORE" --renderer-dir "$BOOK_RENDERER_DIR" \
  --version "$REVISION_VERSION"
```

The returned edition ID identifies the revision proof available for comparison.
Setting the revision current is a separate review action.

The complete verified proof path is also available as one command. It retains
the base edition’s export format, print locator setting, and EPUB spine mode.

```bash
PYTHONPATH=src python3 -m book_studio.build_revision chapter-draft.json \
  --store-dir "$BOOK_STUDIO_EDITION_STORE" --renderer-dir "$BOOK_RENDERER_DIR" \
  --version "$REVISION_VERSION" --epubcheck "$EPUBCHECK_JAR"
```

It emits the imported edition ID after the shared print and EPUB build
succeeds. The EPUBCheck report is retained with the edition. The temporary
preview and export are cleaned up, and selection remains a separate action.

The authenticated build endpoint accepts `replacement` and a three-part
`version` at `POST /api/editions/{edition}/notes/{note}/build`. It returns
the imported candidate's edition ID. Retrying the same anchored edit and
version reopens the existing verified candidate. A different edit needs a
new version, and overlapping requests for the same version share a lock.
Build work has a 100-second API budget.
The UI proxy allows 120 seconds on that route so the API can return its result.
Other routes use the shared server defaults. Configure the API process with
`BOOK_STUDIO_RENDERER_DIR` and `BOOK_STUDIO_EPUBCHECK_JAR`; requests cannot
choose renderer paths. The API uses system Python by default. Set
`BOOK_STUDIO_RENDERER_PYTHON` to a trusted interpreter with the renderer's
dependencies when needed. With the renderer configured, the retained-fixture integration
browser test builds a revision from the retained note, opens the candidate,
checks that the base remains current, and downloads the fresh PDF and EPUB.

For a managed local runtime, put `renderer.json` in the Book Studio scenario
data directory alongside `editions/`. Supply absolute paths for the trusted
adapter directory, EPUBCheck JAR, and optional Python executable.

```json
{
  "directory": "/path/to/shared/studio",
  "epubcheck_jar": "/path/to/epubcheck/epubcheck.jar",
  "python": "/usr/bin/python3"
}
```

Restart through the scenario lifecycle. Startup logs record renderer
availability, and authenticated `GET /api/revision-renderer` reports
availability without disclosing local paths.

## Compare fixed-layout copy proofs

Import the exact base handoff first. Then run from `api/` with the candidate
handoff and its SHA-256.

```bash
PYTHONPATH=src python3 -m book_studio.intake_fixed_copy "$CANDIDATE_HANDOFF" \
  --sha256 "$CANDIDATE_HANDOFF_SHA256" --base "$BASE_EDITION_ID" \
  --store-dir "$BOOK_STUDIO_EDITION_STORE"
```

The command verifies both proof packages, requires matching EPUB page maps,
rejects changed EPUB members outside the mapped page documents, and uses
`pdftotext` to require the before-and-after EPUB story wording on the corresponding
physical PDF pages. This also checks the press interior when present. A 72-DPI
`pdftoppm` comparison also checks the read-aloud proof and optional press
interior for visual changes on those pages and verifies the press cover hash. The
comparison links each changed EPUB page to the corresponding PDF proof page.
PDF and EPUB visual inspection remains part of editorial review.

Add `BOOK_STUDIO_FIXED_COPY_ROOT="$BOOK_STUDIO_FIXTURES/a-place-out-of-the-rain"`
to the browser test to replay the exact page 7 comparison.

## Long illustrated fixture

With the browser replay configured, set `BOOK_STUDIO_LONG_BOOK_MANIFEST` to
the private research run's
`studio-review/long-book-verified-page-jumps/manifest.json`. The replay opens
100 logical pages on a 390 × 844 CSS-pixel viewport, checks logical navigation
and verified PDF jumps at four points in the book, and verifies the 171-page
PDF download against the manifest.

The original NB10 benchmark has repeated text. The shared text mapper
identified only four logical pages and refused an illustration placement.
`book_studio.named_pdf_pages` uses the exact retained PDF's named chapter
destinations and checks the printed heading at each destination. Run with a
local Python that has pypdf installed. After verifying 72 chapter openings,
it maps other opening pages only when two source blocks match one physical
page inside the neighboring chapter bounds. All 100 fixture openings map.
This does not assign continuation pages. BOOK-P2-001 still needs a
physical-phone run.

## Installed CLI replay

Set `BOOK_STUDIO_CLI` to the installed executable, and set
`BOOK_STUDIO_FIXTURES`, `BOOK_STUDIO_RENDERER_DIR`, and
`BOOK_STUDIO_EPUBCHECK_JAR` as above. The HTTP fixture test creates an anchored
planner note through the CLI, builds a fresh proof, and verifies both CLI
downloads against the retained edition. It checks that the base stays current
through comparison, then explicitly promotes the exact candidate.
The test server uses only a loopback fixture credential and a temporary catalog.

## Rebuild an edition with a retained cover

Import the full engine package to retain its canonical `cover-art.*` file.
The edition manifest binds the file to its exact SHA-256. During a
note-backed rebuild, Studio verifies that hash against the engine cover
receipt, stages the cover in the revision preview, and passes its path and
hash to the exporter. The rebuilt edition retains the verified cover for
its next revision.

Older editions without a retained cover use the hash-checked asset path
in their renderer configuration. If the file is unavailable there, import
the complete verified package as a new edition. An in-place change would
invalidate the existing edition ID and its review links.

For an EPUB with explicit section boundaries, check that the rebuilt engine
manifest preserves the ordered `digital.section_starts` list. Check the
rebuilt EPUB’s link landings as well as its EPUBCheck result.

## Publisher EPUB review

The local `book_studio.publisher_review` command verifies the base PDF and
publisher EPUB against their expected hashes and runs EPUBCheck before
importing a separate publisher review edition. The existing editable edition
and its selection stay in place. In the browser replay, set
`BOOK_STUDIO_PUBLISHER_MANIFEST` to that imported edition's `.edition.json` to
verify the labeled publisher EPUB download against the manifest. Pass
`--listing` and `--listing-sha256` to retain the exact listing draft with
the publisher proof pair. The browser replay verifies the listing download
as well when the edition contains it. It also checks the publisher packet ZIP
against the exact edition ID and member hashes. The ZIP contains the print
interior, publisher EPUB, listing draft, and EPUBCheck report.
