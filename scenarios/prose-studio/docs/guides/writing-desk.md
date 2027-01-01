# Writing desk operations

For the current browser flow, begin with [Library and revision](studio-v5.md). Open [Settings and recovery](settings.md) to change defaults. The advanced writing form at `/classic` retains evidence, research, timing and file checks for earlier work. The procedures below use that form unless they name a Library or Training action.

## Move a project between machines

In the Library, open a project and use **Download Studio project** to save a `.prose.json` file, or use **Import Studio project** to create a new project from one. Import never changes an existing project. A project file holds active piece titles, formats, text, briefs, optional artwork and private source notes. It is not a complete backup: edits in progress, comments, history, cut pieces, settings and linked records stay behind.

A project file is UTF-8 JSON with only these fields:

```json
{
  "schema": "prose-studio/project-v1",
  "title": "Notebook",
  "format": "article",
  "pieces": [
    {
      "title": "Opening",
      "format": "article",
      "text": "First line.\n\nSecond paragraph."
    }
  ]
}
```

`artwork` is optional. Each piece may also include optional `brief` and `source` text. A file can hold at most 1 MiB and 1000 pieces. Import rejects unknown fields, duplicate keys and malformed or oversized files. Text is preserved verbatim, including Unicode, whitespace and paragraph breaks.

Treat a project file as plain source text. Never execute it, fetch links from it, attach it to training or mark its contents reviewed. A file contains no identities, accounts, run IDs or ownership proof. `brief` and `source` are private plaintext: anyone who receives the file can read them. Import creates a new project for the person importing it; it does not transfer ownership or sanitize private content. Check a file before sharing it. Agents may help prepare or inspect a file only when the owner asks, and must keep private notes out of logs, prompts and shared output unless the owner approves.

## Write from saved career evidence

From **Job readiness**, choose **Draft résumé** or **Draft cover letter**
on an opening. For a saved version, choose **Open a copy in the writing desk**.
The new tab starts in local-only mode. It carries the job, draft text and
linked facts when available. Review the selected evidence before generating.
Saving creates a writing history entry and leaves the original version intact.

Expand **Saved facts and openings**. Pick a posting, check the relevant facts or add a reusable fact. Choose **Local only** for private work. You can also paste your own text and save the draft to check it without generating a new one.

```bash
prose-studio write openings --json
prose-studio write facts --json
prose-studio write "Draft a concise application with one relevant project" --situation cover-letter --opening "$OPENING_ID" --fact "$FACT_ID" --local-only
```

Repeat `--fact` for more evidence. The run keeps a snapshot of the selected records. The writer receives the selected facts and role details. The posting describes the employer's requirements and cannot substantiate your experience. Use a separate public research query if needed.

### Prepare the other application document

Open a completed draft with an attached opening. Below the editor, choose
**Draft résumé** or **Draft cover letter**. The new tab starts with a fresh
brief and a blank page. Expand **Saved job evidence** to check the posting
and facts as they were when you wrote the first document. The new tab does
not submit anything. Choose **Choose different material** to leave this
selection and use current records instead.

```sh
prose-studio write "Connect one verified result to the role"  --situation cover-letter --material-from RESUME_RUN_ID --count 1 --wait
```

API clients can use `materialFrom` with a completed run ID. The new run
uses local inference and the target situation's current guidance. It copies
only the saved opening and selected facts. Drafts, private context, voice,
source excerpts and research settings stay with the first document. Supply
any new context or voice explicitly. Use a fresh selection instead of
`materialFrom` if you need web research or changed evidence. Compact history
includes the source ID in `request.materialFrom`. A generated résumé never
becomes proof of a personal claim simply because it was saved.

Open the claim notes beneath a draft to compare individual sentences with the original facts. Matching uses shared words and the text around numbers. A changed measurement can trigger one revision. Paraphrases can still be flagged and an incorrect claim can still match. Check the dates, verbs and results yourself. Save again after editing to refresh the comparison.

## Make a reusable situation

Open **Browse situations** and search by name, skill or example. Use the
pencil to edit or **Duplicate** to adapt an existing playbook under a new ID.
Record the audience, evidence constraints, examples and relevant
Prompt Manager skill IDs. Use one ID per line. The same operation from a shell
can update an existing situation by ID.

```bash
prose-studio write situations upsert --request-json '{"id":"client-handoff","title":"Client handoff","description":"Delivery email for an approved freelance milestone","instructions":"Name the agreed outcome, link the deliverable, explain how to verify it and ask for one decision. Leave missing links as placeholders.","skills":["writing-standards"],"examples":["Send the revised landing page for approval."]}' --json
prose-studio write "Ask the buyer to review the layout" --situation client-handoff --local-only
```

Defaults are in `api/internal/prose/library/`. SQLite overrides win by ID.
Use **Pin to the writing desk** to make a custom format available in one
click. The **Document and reader profile** selects the résumé layout and
applicant checks independently of the situation's name. In JSON these options
are `pinned` and `readerProfile` (`general`, `resume` or `cover-letter`).

The router sees titles and descriptions. A local ranking pass puts likely
matches first while retaining every option. Name the deliverable in the title
and describe its distinguishing features. Use `--situation` to skip routing.
When the gateway reports that classification is unavailable, a single
literal title or ID in the brief can resolve the situation. The run records
`route by catalog name` in its steps. For ambiguous briefs choose a format
explicitly. The fallback preserves the same model and privacy settings. The writer receives only the
selected playbook, examples and resolved skill text. The section selectors
in `sections.json.inc` keep unrelated operational directions out of the prompt.
A missing linked skill fails the run. Source labels describe the origin of
guidance. They are never opened as arbitrary file paths.

A timed situation can specify `wordsPerMinute`. Include a numeric duration
such as “30-second short” or “15-minute educational video” in the brief. Longer scripts use a
typed outline, a bounded continuity window and per-beat checkpoints.
The editor estimates speaking time at the selected pace. The preview shows
the planned word range, including constraints such as “at least 15 minutes”.
Use the following command to check the route and length without drafting.

```bash
prose-studio write preview "Explain prime numbers in an educational video at least 15 minutes long" --local-only --wait --json
```

Use `--wait` on generation or `prose-studio write status "$id" --wait --json`
to wait for the same saved job. An optional `--timeout 10m` limits waiting
without cancelling the run. Use `timing.completedBeats` and
`timing.plannedBeats` to follow longer scripts. Check
the actual spoken duration before recording. For a modest shortfall the studio tries one closing passage per short version. An ending outside the range is discarded. A length failure can leave a draft in the run for revision. A restart marks in-flight work interrupted
and picks up queued briefs without replaying an interrupted generation.

## Check facts before writing

Enable **Research** and edit the public question to keep the writing brief out
of Web Search. Without a separate question, search receives the brief. A
draft and background are never added to the search query. The writing model
still receives those fields. **Local only** disables web access.

```bash
prose-studio write "Explain what is known and what remains open" --research-query "Riemann hypothesis current status" --situation educational-video --count 1
prose-studio write "Explain why leaves turn yellow" --source-url "https://www.nps.gov/articles/why-do-leaves-change-in-the-fall.htm" --situation educational-video --count 1
```

Search requires a cited Web Search synthesis from at least two hosts.
If the service abstains, the run stops. Refine the question or supply up to
four exact URLs. Each page must yield a retained passage. A fragment selects
an HTML element. Without a fragment only opening text is read. These passages
are user-selected evidence and have no independent corroboration guarantee.
Review the excerpts, retrieval times and gaps under **View run guidance and sources**.
The run JSON includes the receipt and passage IDs under `evidence.citations`.
Guidance preview does not fetch web pages.

When Web Search returns a recovery step, the guidance panel includes the next
action. **Instructions for a research agent** selects a handoff containing the
public source, explicitly supplied public question and receipt. The draft,
fallback brief and private background are excluded. The receiving agent checks
its harness and existing permissions. Leave sign-in and challenges to the user.
If access is denied, use a different permitted source.

For a failed writing run, share only the output of
`prose-studio write handoff RUN_ID --json` with the researcher. It includes
the recovery steps and receipt, strips query parameters and fragments from
page addresses and omits the draft and private fallback question. Check the
public question and path before sharing. A handoff grants no new permissions.
If the search API was unavailable or found no pages, a `source_discovery`
step can have no URL. Supply the final public URL with the observed excerpt.
If the question is missing, give the researcher only the public question.
Keep the original evidence requirements. Prose Studio labels the observation
as unverified. Budget refusals return `wait` without a resume command.

When `acceptsExcerpt` is true, save the permitted observation as one JSON
object with `url`, `retrievedAt` (RFC3339), `excerpt` and optional `title`.
The writing agent can then submit it without copying the original request
or putting the excerpt in the shell arguments.

```sh
prose-studio write recover "$RUN_ID" --browser-source - --json
prose-studio write status "$NEW_RUN_ID" --wait
```

This creates a separate run linked by `recoveredFrom`. The original failure
and receipt remain intact. Runs with a saved playbook and guidance reuse them
along with the original background facts. Start a fresh request to use changed
facts or instructions. Recovery replaces the failed lookup with supplied
evidence and does not establish independent verification. The writer uses local inference. For exact pages,
`retainedPages` counts the passages already pinned, including their original
receipts and retrieval times. `remainingPages` counts only unread pages after
the failure. When this is positive, review those pages and explicitly add
`--retry-remaining` to fetch them. Start a fresh lookup for newer evidence. The initial
submission returns only the new ID, status and parent ID. Keep full status
and `--wait --json` responses private because they include the writing brief.

Choose **Replace this lookup with a browser excerpt** to record a permitted
passage. Confirm the final URL and actual retrieval time. Remove account
details, private parameters and anything you cannot share. The desk shows the number of retained pages.
Choose **Resume locally** when no pages remain. Otherwise check the list
of unread URLs and authorize that lookup before resuming. The desk uses
the failed run's saved brief. Save any intervening edits separately. The new run keeps the supplied observations in history
with `origin: browser`. They have no Web Search receipt and do not satisfy the
independent verification threshold. Selecting a fresh search still requires
that search to succeed.

For example, this fictional schedule demonstrates the CLI input format.

```bash
prose-studio write "Draft a workshop reminder" --local-only --situation email  --browser-source '{"url":"https://example.org/workshop","title":"Schedule","retrievedAt":"2026-01-04T08:15:00Z","excerpt":"The workshop opens on Tuesday."}'
```

Repeat the flag or set `browserSources` in the JSON brief. Use up to four
browser excerpts and exact pages combined. Each excerpt can contain up to
6,000 bytes. Avoid pasting private content into shell history.

For timed English briefs, ask to “credit the sources” to append the exact URLs
from the evidence record separately from the spoken script. Run the integration
check with `PROSE_STUDIO_SOURCE_TEST=1 go test -count=1 -run TestLiveSourceWriting ./internal/prose`
from the API directory. Set `PROSE_STUDIO_LIVE_TEST=1` and `AI_GATEWAY_URL` as
well to exercise live skills and local inference on the public passages.

## Ask another writer for a complete version

On the **Brief** page, expand **Work with another writer**. The panel builds a self-contained assignment from the piece format and the intended reader and effect. **Include source text** and **Include current draft** start unchecked. Private notes, comments, review notes, status and other piece details never enter the assignment. Review the read-only **Writing assignment preview** before sharing it. If you include source text, check the full source field for private details because it is copied verbatim. Changes to the format, brief, source or selected fields update the preview.

Choose **Copy assignment** to copy the exact preview to the system clipboard. If browser clipboard access is denied or unavailable, the preview is focused and selected so you can copy it manually. A copied assignment is ordinary text. Prose Studio cannot control how the clipboard, another application or the person you share it with handles it. Copying the assignment does not contact an outside model, writer or service, and it grants no permissions or access. Share the assignment only through a channel you choose.

When a complete version comes back, paste it into **Returned version** and choose **Compare returned version**. Whitespace-only input and text identical to the current draft are rejected. Comparing records the pasted version as a manual proposal on this installation and does not ask a model to rewrite the draft. Your current draft stays unchanged and the proposal opens for review. If the comparison fails, the pasted text stays in the field.

The desk saves a snapshot of the current draft before recording the proposal. Use the comparison to inspect the changes, choose only the edits to keep and read **Preview**. Accepting the selected edits creates a child version. The original draft, snapshot and complete returned proposal stay in history, so you can revisit the proposal or take a different selection later. If you edit the draft, compare again before choosing edits. See [Revise a library piece](#revise-a-library-piece) for the proposal controls and **Versions** for snapshots and selective restores.

For a technical example, an assignment can ask for a short explanation of a documented retry limit. Include the source text only when you can share it. If the source gives a retry count and no timeout, remove any returned timeout value, error code or incident story that the source does not support. Technical formatting and confident wording do not establish that a claim is true.

This panel handles one assignment at a time. For the separate local batch evaluation of sixteen fixed audience briefs, including export, import, scoring and privacy limits, see [External-writing draft review](external-writing.md).

## Revise a library piece

Open a piece and choose **Give feedback**. Describe the problem and why it matters.
For a passage edit, select plain text within one line that occurs exactly once.
Save the comment to return later, propose a manual edit or request one or two
local alternatives. For technical documentation, opt in to **Technical
documentation rewrite** to request a constrained whole-piece rewrite. It clears
any passage scope, preserves facts, steps, numbers, code, links and privacy
wording, and only makes a proposal for review. If the server rejects the rewrite
because a material detail changed, the original draft remains intact. Leave the
option off to keep the ordinary editorial flow unchanged. By default a revision
reuses the original run’s evidence.
To replace it, review the current brief, voice, situation and private source
notes, then choose the current brief when generating. This creates a linked
local run with those inputs. Changing them again before acceptance requires
a fresh revision. You can keep writing during generation. Only waiting work
can be cancelled. If inference fails, your working text and request stay available.

Open the proposal, choose the edits to keep and read **Preview**. If you changed
the draft, check the original, current text and proposal before choosing again.
Editing a proposal invalidates earlier choices. Accepting edits creates a child
version and keeps the full proposal. **Versions** also lets you take selected
changes from an earlier version or restore it as a new child.

A private final read stays with the piece. An operator verdict belongs to
the verified original in the review ledger. Reopen the original if its flags
changed. Exporting freezes a clean version of each included piece in outline
order. A changed chapter or stale outline requires a fresh preview. Export
leaves the source document and any external publishing destination untouched.

### CLI and API

Run `prose-studio write desk help` for the full command list. Read the current
generation with `open` after any edit. Save each mutation key until its response
arrives. Retrying with that key and the identical input recovers the operation.

```sh
prose-studio write desk list --status review
prose-studio write desk open --piece "$PIECE"
prose-studio write desk feedback --piece "$PIECE" --generation "$GEN"  --message "Keep the date and shorten the introduction" --key "$FEEDBACK_KEY"
prose-studio write desk feedback --piece "$PIECE" --generation "$GEN" --message "Rewrite for a new reader" --route instructional --key "$REWRITE_KEY"
prose-studio write desk request --request "$REQUEST" --events
prose-studio write desk diff --piece "$PIECE" --request "$REQUEST" --generation "$GEN"
prose-studio write desk diff --piece "$PIECE" --request "$REQUEST" --generation "$GEN" --select "$HUNKS"
prose-studio write desk accept --request "$REQUEST" --generation "$GEN"  --token "$TOKEN" --select "$HUNKS" --key "$DECISION_KEY"
```

Use the IDs and token returned by the comparison. Separate selected IDs with
commas. Omit the selection for all changes only when the base still matches.

Under `/api/v1/studio`, POST with a quoted piece generation in `If-Match`
and a unique `Idempotency-Key`. A comparison is read-only and needs just
the generation. A reused key with different input returns 409. On 412,
read the current copy and compare it again before deciding.

| Path | Body or result |
| --- | --- |
| POST `pieces/{id}/requests` | Supply `message`, optional `passage` and `count`. Use `newBrief: true` for newly reviewed inputs, `saveOnly: true` for a note or supply a full `candidate` for a manual proposal. Supply `route: "instructional"` only for a generated whole-piece technical documentation rewrite of a nonempty draft; omit `passage`, `saveOnly` and `candidate`. A declined or rejected rewrite saves no proposal and leaves the draft unchanged. |
| GET `pieces/{id}/requests` | Feedback summaries, newest first. |
| GET `requests/{id}` | Status, frozen base, available alternatives, selected changes and any resulting revision. |
| POST `pieces/{id}/compare` | Supply `requestId`, a one-based `version` and optional `selected` IDs. A `candidate` override recalculates changes. Ranges use UTF-16 offsets in `currentText`. |
| POST `requests/{id}/decisions` | Use `action` of `select` or `apply` with the comparison token and same inputs. Use `cancel` for waiting work or `discard` for an unused proposal. |
| POST `pieces/{id}/handback` | Send `{}` to freeze and read the clean revision. |
| POST `projects/{id}/handback` | Use the project generation and send `pieces` with every uncut ID and generation in order. The server validates the entire outline before saving snapshots. |

## Earlier runs and compatibility commands

Use `prose-studio write history` or `prose-studio write history --summary --json`
to find a run ID. The original writing view requests `GET /api/v1/studio/runs?view=summary`
and loads each full run when opened. Summaries include up to 120 characters
of the brief. Keep them private. The original `write history --json` and
unfiltered API return complete records, including drafts and source material.
Use `prose-studio write status RUN_ID --json` for just one complete record.

### Revise a legacy run with saved sources

Open a completed run, choose a version and edit its text. Expand **Revise
with saved sources** below the editor. Enter a change and choose **Revise
locally** for two alternatives, or **Save edits without AI** to keep your
manual revision and refresh evidence checks. This creates a separate history
entry. Changes to the upper brief and material picker apply to fresh runs.

```sh
prose-studio write "Cut the opening to one sentence" --revision-of RUN_ID --version 2 --wait
prose-studio write save --revision-of RUN_ID --version 2 --draft "$edited"
```

For a targeted edit, select a phrase inside one line, open **Revise with saved
sources**, check **Change only one passage** and verify the words shown. You
can also paste the phrase. Choose text that occurs exactly once. Leave list,
link, citation, table, page and emphasis markers outside the selection.

```sh
prose-studio write "Start with Tested" --revision-of RUN_ID --wait  --passage "I was responsible for testing checkout forms."
```

The API accepts the same phrase in `passage`. Prose Studio sends that portion
of the draft to local inference along with the original brief, instructions,
context, voice and evidence. It inserts each replacement into the full draft
without regenerating the surrounding text. It rejects ambiguous selections
and multiline or formatted replacements. Review the rendered result because
longer text may still wrap differently. Omit the passage for a full rewrite.

The CLI defaults to version one and a single result. Use `--count 2` for two
alternatives. API clients send `revisionOf` and `version` with `message` to
`studio/write` or with `draft` to `studio/save`. A supplied draft replaces
the selected version's text as input. The saved situation, role, context,
voice versions, job evidence and research remain fixed. An earlier manual
save may have no resolved skills or situation yet. In that case the first
generation resolves them. Revisions use local inference and never refresh
web sources. Check source dates before relying on a time-sensitive claim.
For changed evidence or a new web lookup, start a fresh writing request.

## Inspect and export

**Review and export** opens reader inspection, PDF and Word tools, and
model controls. Local checks show the plain text, possible generic phrasing,
résumé fields and job keyword overlap. They cannot predict a hiring decision.

To inspect a document without changing the draft, choose a PDF or DOCX in
**Reader view**. For an export, choose **Check PDF text** or **Check Word text**
under **PDF & Word**. Studio compares the visible words in order with the
text extracted from those exact bytes. It ignores whitespace changes and
standalone bullets. At the first difference, compare the two words shown.
An end marker on one side means that version ran out of text. Check the
surrounding lines, especially numbers, dates, links and table cells. Fix
the draft or layout and check again. A match only covers the text. Open
the file to verify the appearance and link destinations.

The CLI includes the same check in `write export --json`. When
`draftComparison.matches` is false, `position` counts words starting at 1.
A missing `draft` or `reader` value indicates the end of that text.
A missing comparison means the check did not run. Ordinary file inspection
has no draft to compare with.

Review the extracted name, email, phone, headings and dates.
The comparison starts with the selected opening. History restores the posting
captured when the run was saved. Editing the job description here affects
only the comparison. It stays available across the reader and export panels
until you choose another opening, load a run, start a new page or reload.
Choose **Restore saved posting** to undo the override. If no description
was saved, paste it here. Choose **Compare with job** and expand **Where the terms appear** to check each match
against its original line. Duplicate terms count once. The vocabulary and
aliases live in `api/internal/inspection/resume.json`. A missing keyword is
a review prompt, never a reason to claim a skill you lack.

The reviewed file stays in browser memory for download while that version is
selected. Editing the document resets its review. The reader uses PDF reading
order and Word body text without editor markers. Headers, footers, columns
and scanned content may extract differently in other software.

**Inspect recipient view** runs locally first. The reader sees formatted
draft wording, with link labels and table cells. Source markers and supported
links’ destinations are excluded. Uploaded documents use the extracted text.
Review the numbered examples of repeated lines, template remnants and vague
wording. English phrase groups live in `api/internal/inspection/review.json`.
Each group shows up to four examples.

The local review also attempts an English spelling check using the host's
`aspell` and `en_US` dictionary. It identifies up to 20 distinct words with
their first line; names, abbreviations, and technical terms may be valid even
when absent from the dictionary. If the executable or dictionary is missing,
the review explicitly reports that spelling was unavailable. This is not a
grammar checker, and a clean spelling result does not establish correctness.

Inspection also attempts a separate local English grammar and style check using
`harper-cli`. It sends reader text to the local process via
standard input, shows up to 20 suggestions with line numbers, and reports
when the checker cannot run. Run `vrooli scenario setup prose-studio` to install
or repair the [local checker](../reference/configuration.md). The API can also
use a separately installed Harper CLI on its PATH. Review suggestions in
context. A clean result does not guarantee correct grammar.
For résumés, recognizable date ranges inside an Experience section can also
surface possible gaps of at least six months. Dates and section headings may
be missed or misread; a gap is not necessarily a problem, and this check does
not know the person's complete history. Résumé and cover-letter figures are
flagged for evidence review rather than verified automatically.

For an external comparison, select each destination and choose **Send to
selected detectors**. Each receives the full reader text and may charge for
the scan. Approval resets after each request and when the draft changes.
Pangram reports segment shares. [GPTZero](https://docs.gptzero.me/quickstart/)
reports document class probabilities. Do not average the two or infer
authorship from either. An unavailable detector has no configured key.
A configured key does not guarantee a working account or available credits.

Set server-side `PANGRAM_API_KEY` or `GPTZERO_API_KEY` through the host’s
secret configuration. Restrict the list with
`PROSE_STUDIO_INSPECTION_DETECTORS=pangram,gptzero` or `none` for local
review only. For another provider, implement the inspection Detector
interface and add its factory in the providers map. Implement `Available()`
to report missing configuration without sending text.

API callers should POST `text` and `situation` to `inspection/analyze`
for local notes and the `providers` list. For an approved external scan,
repeat the request with `consentExternal: true` and the selected names in
`detectors`, for example `["pangram"]`. Consent alone no longer selects
every provider. Invalid selections return HTTP 400 before dispatch.

Choose **Insert table** for two rows and two columns after the current
paragraph. In the visual editor, click a cell to edit its text. In **Edit
source**, add rows or columns with the same number of cells on adjacent lines.

```text
| **Role** | **Dates** |
| Product designer | 2023–2026 |
```

Word export and PDF preview use native Word tables. Reader view separates
Word cells with tabs. Word import keeps simple rows with 2 to 16 columns.
Cells use one line each. Separate paragraphs within a cell become spaces.
Use `&#124;` for a literal vertical bar in cell source. Review widths, merged
cells and nested tables manually. PDF import extracts text without table
structure.

Import PDF or DOCX as editable text. If a Word file has text in headers or
footers, review the combined draft before replacing your work. Move contact
details into the body and remove repeated labels and page numbers. Each
referenced header or footer part appears once, including different first
or even page variants. Export keeps the reviewed text in the body.

Reader view and `write inspect` show these parts separately. The `header`
and `footer` fields stay outside the body text used for résumé matching.
This lets you spot details a body-only parser can miss.

Complex document layout, comments, images
and tracked changes are not retained. For an image-only résumé, choose **Read scanned PDF**. Local English OCR
reads every page, including pages with existing text. Review the recognized
copy and correct it before replacing the draft. Cancel to leave the draft alone.
Export a fresh PDF and check its text in Reader view. OCR cannot establish
that the original file has readable text.

The scan route uses the same multipart file field as normal import with
`POST /api/v1/formats/import?ocr=1`. It returns `method: "ocr"` and
`language: "eng"`. The server needs Poppler (`pdfinfo` and `pdftoppm`) and
Tesseract with English data. It processes one scan at a time, up to ten
pages per file, with a one-minute deadline. Remove blank pages first.
If a page produces no text, import stops to avoid returning a partial draft.
Reader mode uses embedded text only and rejects OCR.
Choose **Visual editor** to edit formatted paragraphs directly. Résumé drafts
open in this mode when the browser supports native editing commands. Select
a line or phrase and use the heading, bullet, bold or italic controls.
Choose **Insert page break** to start a new page after the current block.
In the visual editor a dashed rule marks the boundary. In source, put
`[[page-break]]` on its own line, or delete that line to join pages.
Word and PDF exports honor these breaks. Editable PDF imports preserve page
boundaries, including those recognized with OCR. Word imports keep explicit
body page breaks and paragraph breaks set with Page break before. Word’s
automatic pagination can change when the font or margins change. Check the
rendered preview for overflow before sharing. Reader review omits the markers.
Use the browser’s undo and redo shortcuts before switching modes. Choose
**Edit source** to see the exact draft sent to the writing model and saved in
history. Browsers without native editing commands use the source editor.
Pasting uses clipboard text and discards embedded objects and external styling.
Select a portfolio label and choose **Insert link**. Enter an HTTP or HTTPS
address or a plain email address. Check each destination before sharing.
Word uses native hyperlinks, list bullets and tab stops. The PDF keeps the
clickable links. Reader text includes the label, so make the email address
itself visible when a recruiter needs to extract it. Only simple single-level
bullets and supported external links are restored on Word import.
The source editor shows the markers. Word and PDF render the styles, and importing
a generated DOCX restores those markers. The résumé layout emphasizes
the first line as the name. PDF export and preview render the same DOCX
through LibreOffice. PDF text extraction requires pdftotext. Check page breaks
and the imported text before sharing.

## Review an email, proposal or script

```sh
prose-studio write review RUN_ID --version 2 --wait --json
prose-studio write review - --situation email
```

Review runs locally by default. The first draft is selected unless you specify a version.
For saved drafts Prose Studio removes heading and emphasis markers, keeps link
labels and separates table cells with tabs. Standard input is literal plain
text, including any URLs. Plain output lists findings and provider configuration.
Use `--json` to check the private `readerText` and `providers` fields.
Configuration alone does not guarantee provider availability.

Only after approving the exact text and destination, repeat the completed review
without `--wait` and add `--detector NAME --consent-external`. Repeat
`--detector` for each approved provider. Each scan can incur charges.
Only the selected text goes to these providers. Any contact details in that
text go with it. Review each detector's status before interpreting its result.
Short messages are particularly difficult to classify. No score proves authorship.

## Export and review from the CLI

A dash as input reads the exact text from standard input. Pipe the approved text to the command or paste it and close standard input.

Use an existing writing run or pipe editable UTF-8 text to `write export -`.
The extension chooses PDF, DOCX, source text (`.txt`) or Markdown (`.md`).
The command defaults to the first draft and refuses existing destinations.
PDF and DOCX exports require readable rendered text before writing. Raw
`.txt` and `.md` exports request `txt` or `md` from the export API and must
match the selected draft byte for byte; the command still runs the local
reader review on the returned bytes. Add `--clean` to a `.txt` export to
request `plain` reader text from the same API. It removes common Markdown and
keeps links intact. A clean copy is not source-equivalent: the command
inspects the clean copy itself, not the original draft. `--clean` is
rejected for `.md`, PDF, DOCX and `inspect`.

`write inspect` reads PDF, DOCX, UTF-8 text and Markdown files. Plain `.txt`
bytes are the reader view, so the command does not upload them or reinterpret
Markdown punctuation in them. Markdown files use the reader import.

A run classified as a résumé uses that layout automatically.
Use `--resume` for a manual résumé. `--job-file` reads a plain UTF-8 job
posting and enables résumé review. Résumé exports automatically compare the
rendered file with the opening saved in that run, when it has a description.
An explicit file takes precedence. In JSON, `jobSource` reports `snapshot`
or `file` when a comparison ran. The snapshot summary omits the posting text.

```sh
prose-studio write export RUN_ID --version 2 --wait --out letter.docx
prose-studio write export RUN_ID --wait --out post.txt
prose-studio write export RUN_ID --wait --out post-clean.txt --clean
prose-studio write export - --out draft.md
prose-studio write export - --resume --out resume.pdf --job-file role.txt
prose-studio write inspect resume.pdf --job-file role.txt --json
prose-studio write inspect notes.txt --json
```

The review is local to Prose Studio. Neither command invokes external
detectors or OCR. JSON includes the file SHA-256, extracted text under
`analysis.readerText`, line evidence, and any requested résumé and match
results. For raw `.txt` and `.md` exports, `draftComparison.matches` records
the exact byte check against the draft; a clean `.txt` export has no source
comparison and its analysis covers the clean copy. Treat this output as
private. For PDFs the reader compares plain extraction and physical layout
with whitespace normalized. If the two differ, `readingDifference` shows the
first differing excerpts. Check dates, headings and contact information in
the rendered document. This comparison cannot predict any particular
employer’s parser.

## Try a writing voice before training

Expand **Writing voice** and choose **New voice**. Name the voice, add
preferences or samples, then choose **Save voice**. You can use the current
draft as a sample. Remove names and private details first. Use only text
you may reuse. **Style library** reads the same versioned styles. Choose
**Review or edit** to see one and save a new version.

```bash
prose-studio write voices --json
prose-studio write "Ask for feedback on the first layout" --voice client-notes --count 1 --wait
```

Replace `client-notes` with the selected key. Selecting a voice sets local-only
inference and disables web search. Browser excerpts remain available. A new
submission uses the latest active version of the voice and each inherited
style. The queued run pins those versions under `voiceVersions`. Editing a
style later will affect subsequent submissions, including revisions from
history. Source files and frozen styles stay read-only.

The voice adds directives, preferred terms, phrases to avoid and writing
samples to local generation. Keep the combined reference material under
12,000 bytes including JSON framing. The classifier receives the brief alone.
Style samples are stored in the local style registry and omitted from the
history API. The model can still echo details, so inspect the result.
Creating a style neither trains a model nor changes the configured role.

## Choose a model or train a voice

For a new set use [Training](training.md). The classic model tools below remain available to inspect prior datasets and jobs.

Gateway roles control selection. The default route is local-first.
Choose `write.default` for general writing, `write.human` for natural phrasing
or `write.diverse` to explore alternatives. Older drafts may show
`author.generator`, which AI Gateway routes to code generation. Open the
draft, select a writing role and start a fresh request to continue.

Use `prose-studio write models` to see the local candidates listed by AI
Gateway. Multiple roles can share one model. Inventory status describes
the provider configuration and cannot guarantee that a run will succeed.
In the desk, open **Model usage** under a generated draft or use
`prose-studio write receipt RUN_ID --json`. This view omits the draft,
context and evidence. It shows the recorded steps, which may include
routing, planning, drafting and review. A manual save has no inference steps.
Zero usage or cost fields can mean the gateway did not report a value.
Cost is in millionths of a US dollar. The ledger remains authoritative for billing.
Run steps report the actual model, provider, token usage and cost when
returned by the gateway. A selected role does not pin a model binary.

For persistent sample sets use [Training](training.md). In the classic **Models & corpora** tool, expand **Build a corpus from my writing**.
Combine independent UTF-8 text or Markdown files with reviewed samples.

- Choose **Browse saved drafts** to list recent completed versions. Select one
  version per run and choose **Add draft for review**. The sample contains
  the visible draft text. Prompt fields, evidence records, hidden link targets
  and alternate versions are excluded. A warning identifies model calls
  in that run. A manual save alone cannot establish authorship.
- Choose **Read a PDF or Word document** to extract embedded body text.
  The selected file goes to the local document reader. Check the order of
  paragraphs and remove private details before building. For a scanned PDF,
  use the editor’s explicit OCR option and correct the text before saving it.

Editing or removing a sample affects only this collection. Choose independent
documents, avoid multiple revisions of one piece and check every sample for
personal details and other authors' words. Use at least two documents and
stay below 950 KB combined. Confirm local training rights for the final
selection. Changing it clears that confirmation. Building starts no training.

Forge first checks the complete documents for sensitive text. Studio
divides long samples into passages of at most 960 UTF-8 bytes for the
1,024-token training window. Paragraph and sentence boundaries take priority.
Forge checks the resulting rows again and keeps passages from the same
document together when assigning training and held-out splits. The builder rejects duplicate documents before ingest. Forge verifies the resulting manifest. Existing
corpora keep the original rows. Build a new version to apply this change. The default dataset folder follows Model Forge's
data root. The operator may set `MODEL_FORGE_DATA_ROOT` to an absolute dataset
directory. Existing text ingest specs must be under that directory.

Select the verified corpus and an installed local base under **Training readiness**.
**Prepare training job** checks the corpus permission, verifies checkpoint digests,
generates a held-out rewrite suite with the `rewrite_v2` screen, pins the LoRA or qualified QLoRA trainer and creates a Forge job. The screen rejects changed menu paths, emphasized labels, links and privacy or consent sentences in addition to changed facts, dates, quantities and inline code. Older pinned suites keep their original `rewrite_v1` grader.
The job ID fills in automatically. Existing Forge IDs also work. The local model
catalog requires a reviewed unrestricted acquisition receipt and a causal LM
configuration under the Forge models directory. Set `MODEL_FORGE_ROOT` for a
non-default Forge installation.

**Preview plan** runs a Forge dry run. Check the actual checkpoint, corpus,
split, recipe, epoch count and rank under **Review training plan**. Expand
**Full plan and SHA-256** to check paths, arguments and the plan fingerprint.
Changing the job or running another preview clears approval. After review,
explicitly authorize submission to the host queue. Enter the estimated duration. Choose the next available slot or wait for a quiet period. Both use the same capacity checks. In History, read the queue's timing and current reason for waiting before retrying.
Check the held-out rewrite results for omissions and changed facts. The deterministic screen cannot confirm
taste or factual accuracy, so review factual fidelity and voice against your samples separately. The candidate remains private and the writing role
keeps its existing model until a qualified adapter is promoted and served through
[Model Forge](../../../../resources/model-forge/docs/ADAPTERS.md).
An invalid ledger record appears under `jobs.invalid_jobs` and remains ineligible for use.

## API and checks

Paths below are relative to `/api/v1`. Use JSON except for multipart file import.

| Operation | Contract |
| --- | --- |
| GET or PUT `studio/situations` | List playbooks or upsert a situation object |
| POST `studio/write` | Submit message, situation, context, draft, mode, count, model, localOnly, research, researchQuery, sourceUrls or preview. Returns HTTP 202 |
| GET `studio/runs`, `studio/runs/{id}` | Last 100 runs or one complete run |
| GET `studio/runs/{id}/handoff` | Research steps, explicit public question and recovery scope |
| POST `studio/runs/{id}/recover` | Queue supplied `browserSources` with optional `retryRemaining` |
| POST `studio/save` | Persist a manual draft without inference |
| POST `inspection/analyze`, `inspection/resume/parse`, `inspection/resume/match` | Inspect text or compare resume and job |
| POST `formats/import`, `formats/export`, `formats/preview` | Upload file or render text with title, style and format |
| GET `models/roles`, `models/report` | Role choices, manifest paths and Forge report |
| POST `models/datasets/{build,inspect,verify,ingest}` | Build from samples or operate on a reviewed corpus |
| POST `models/jobs/prepare` | Create a pinned local LoRA or qualified QLoRA job from a verified Studio `file` and local `base` ID |
| POST `models/jobs/run`, GET `models/jobs/{id}/events` | Preview or submit a job and follow its events |

For API clients, send `jobId` and `dryRun: true` to `models/jobs/run`.
After the operator reviews the plan, submit the same job ID with `runEstimate`, explicit `allowReclaim` approval, optional `startNow` for the next available slot, the returned
`plan_sha256` as `planSha256` and the explicit confirmation
`I reviewed the plan and authorize training`. A missing digest returns HTTP 400.
A changed plan returns HTTP 409. Review the new preview before proceeding.

From the API directory, opt into local integration checks with
`PROSE_STUDIO_FORGE_TEST=1 go test -count=1 ./internal/models` for a temporary
synthetic corpus, or set `AI_GATEWAY_URL` to the local scenario URL and run
`PROSE_STUDIO_LIVE_TEST=1 go test -count=1 -run TestStudioLiveLocal ./internal/prose`.

To include job creation and a dry run in the synthetic corpus check, set
`PROSE_STUDIO_PLAN_TEST=1` alongside `PROSE_STUDIO_FORGE_TEST=1`. This needs an
installed reviewed base and trainer. The test uses a temporary ledger.

### Local routing and script checks

From the API directory, set `AI_GATEWAY_URL` to the active local gateway.
Use `PROSE_STUDIO_ROUTING_TEST=1 go test -count=1 -run TestLiveSituationRouting ./internal/prose`
for thirteen built-in formats and one custom format. The optional
`PROSE_STUDIO_LONG_TEST=1 go test -count=1 -timeout 16m -run TestLiveLongScript ./internal/prose`
runs a full local example. Inspect the transcript for correct reasoning,
complete answers, continuity and pacing. The word count estimates duration.

### Audience acceptance checks

`TestAudienceLive` replaces the old length-only smoke loop with source-backed
briefs and concrete checks. It uses an isolated in-memory Studio store and the
local loopback Gateway only. Each case cites public repository files under
`scenarios/prose-studio`, `scenarios/web-console`, `scenarios/test-genie` or the
root docs; the test verifies every quoted excerpt against its source file before
calling a model.

```sh
cd scenarios/prose-studio/api
AI_GATEWAY_URL="http://127.0.0.1:$(vrooli scenario port ai-gateway API_PORT)" \
PROSE_AUDIENCE_LIVE=1 \
PROSE_AUDIENCE_OUT=/tmp/prose-studio-audience-acceptance \
go test -timeout 80m -count=1 -run '^TestAudienceLive$' ./internal/prose
```

The suite has sixteen cases with one draft each. Per-case limits are four
minutes for short formats and nine minutes for each technical article, so the
worst-case suite duration is 74 minutes; use `-timeout 80m`. Set
`PROSE_AUDIENCE_CASES` to a comma-separated list of IDs to rerun a subset. Set
`PROSE_AUDIENCE_OUT` to a private directory to control where the JSON receipt
lands; otherwise a private temporary directory is used. The receipt is written
even when cases fail and records the brief, audience, medium, evidence paths,
full draft text, character and word counts, and per-draft rejection reasons.
File mode is `0600` inside a `0700` directory.

| Case ID | Group | Situation | Medium |
| --- | --- | --- | --- |
| `social-post-preview-refresh` | existing | `social-post` | long X post |
| `social-post-restore-versions` | existing | `social-post` | compact X post |
| `ai-ugc-web-console-browser-approval` | existing | `ai-ugc` | 15-second vertical script |
| `ai-ugc-rewrite-decline` | existing | `ai-ugc` | 20-second vertical script |
| `hooks-web-console-file-editor` | existing | `hooks` | two hooks with reveals |
| `hooks-prose-plan-audit` | existing | `hooks` | two hooks with reveals |
| `launch-video-web-console-editor` | existing | `launch-video` | 20-second product film |
| `launch-video-browser-share` | existing | `launch-video` | 15-second product film |
| `directory-page-web-console-previews` | existing | `directory-page` | three-entry comparison |
| `directory-page-shipped-surfaces` | existing | `directory-page` | three-surface directory |
| `email-manuscript-timeout` | email | `email` | support email |
| `email-desk-rehearsal-upgrade` | email | `email` | maintainer email |
| `reddit-restart-operation-id` | reddit-social | `social-post` | Reddit self-post |
| `social-test-genie-attachment` | reddit-social | `social-post` | compact social post |
| `technical-blog-resume-manuscript` | technical-blog | `technical-article` | ~500-word article |
| `technical-blog-browser-consent` | technical-blog | `technical-article` | ~500-word article |

The checks require the concrete behavior in each brief, enforce the requested
audience and medium, reject invented prices, percentages, quotes, testimonials,
contact details, links, urgency, deadlines, personal anecdotes and placeholders,
and accept varied phrasing. They do not require rote sentences. Run the offline
fixture and validator checks without a Gateway:

```sh
cd scenarios/prose-studio/api
go test -count=1 -run '^TestAudienceAcceptance' ./internal/prose
```

## From evidence to publishable drafts

In the writing desk choose a situation, paste the facts and select two versions. The same IDs work with `prose-studio write`. Choosing a situation skips classification. Use one version for a targeted repair.

| Situation | Bring | Check the result |
| --- | --- | --- |
| `social-post` | A reader, a moment and a verified fix | Can someone use the takeaway directly from the post? |
| `hooks` | A claim and what the audience can actually see | Does the next line or shot repay the promise? |
| `directory-page` | A real query, dated records, links and constraints | Can a visitor pick a suitable option and verify it? |
| `ai-ugc` | A real demo, one objection, presenter and disclosure details | Does the same prop stay in frame through the decisive action? |
| `launch-video` | Captures, duration, intended action and any audio constraints | On mute, can someone point to what changed? |

```bash
prose-studio write 'X post for developers. Our health probe followed a login redirect to HTTP 200. Give the three checks to catch this. Final URL, content type, expected JSON field.' --situation social-post --count 2 --local-only --wait
```

**Expandable incident**

Our uptime check passed. It had just tested the login page.

The probe asked for JSON. The server sent it to sign-in. The probe followed the redirect, got a perfectly good HTML page back and marked the service healthy.

Here’s the test I’d add before trusting that green light again.

Run the probe signed out. Log the URL it landed on. Check the response type. Then try to read one field your app actually needs.

If the login page can pass, the check still needs work.

**Answer first**

Three checks to add to a health probe that follows redirects

1. Did it land on the expected URL?
2. Did it return JSON?
3. Is the field you depend on present?

A login page can pass a 200 check.

I’d start with the second version for developers writing a probe. Its numbered questions can go straight into a code review. Test the longer opening for incident retrospectives. Compare detail opens per impression where available, then check saves per impression over equal windows. Both predictions need audience data.

The prose-studio skill owns the shared opening library. The situation sources link to the original references. For a filmed launch, hand the selected script and genuine captures to the launch-video skill. The post and script tools do not publish, create a directory site or render a film.

### Local human-voice writing

The default **Human voice** role (`write.human`) uses a local-first profile. On a host with capacity, it prefers the measured stronger local writer (Gemma 4 12B through `write.default`), then keeps the specialized AMKemma 3.3 Write local fallback, and finally walks its ordered hosted fallbacks. Run `prose-studio write models --json` or inspect the run's `steps`/receipt to see the exact provider and model that served a draft. See [Local writing models](local-writing-models.md) for model rights, capacity, review evidence and fallback details.

### Optional personal experiments

Choose **Cadence-9B · noncommercial only** in Models or run the following for personal research.

```bash
prose-studio write 'Write a short personal note thanking my neighbor for watering the basil.' --situation email --model write.cadence --local-only --count 1 --wait
```

[Cadence-9B by abhisheke203](https://huggingface.co/abhisheke203/cadence-9b) uses [CC BY-NC 4.0](https://creativecommons.org/licenses/by-nc/4.0/). Use an eligible model for paid work or anything intended to earn money. The role has one local candidate and no hosted fallback. On a new machine run `scenarios/prose-studio/scripts/install-cadence.sh` with Ollama running on loopback. Set OLLAMA_BIN if needed. The installer checks the pinned [bartowski Q4_K_M quantization](https://huggingface.co/bartowski/abhisheke203_cadence-9b-GGUF) before import. Verify the resulting digest against the Ollama policy when changing runtime versions.

Ollama 0.30.10 needs separate QKV, gate, beta and alpha entries. The installer rewrites only the tensor index and checks the resulting file against a second digest. Budget disk for two 5.8 GB files plus the Ollama store. The original upstream file alone imports successfully but fails at first inference on that runtime.

## Review what the model actually wrote

A completed run means text was generated. Compare the result to the input before using it. Small local models sometimes supply plausible details that change the story. In one trial a model invented a 400 response and a successful fix. The source footage showed a 200, a login page and a probe catching a missing field. Reject a cut that would require those invented assets.

Here are two 15-second edits using only those three supplied clips. Both target developers checking an API. Keep them silent and use the same closing copy.

| Time | A · Start with the symptom | B · Start with the diagnosis |
| --- | --- | --- |
| 0–3 s | Hold on the green 200. “What passed?” | Hold on the missing-field warning. “What failed?” |
| 3–7 s | Match the center of the badge to the login form. “The login page.” | Cut back to the green 200. “The status looked fine.” |
| 7–12 s | Return to the probe. Hold the warning in place. “The field we needed was missing.” | Reveal the login form. “We got a sign-in page instead of data.” |
| 12–15 s | Keep the warning visible. “Check the body.” | Return to the same warning. “Check the body.” |

Try A first. The green badge and the question create a puzzle with a visible answer four seconds later. Test by asking a viewer to name what the probe checked after one muted viewing. A meaningful answer mentions the sign-in page or the missing field.

For directory pages, compare every restriction, date and price against the record. For creator videos, verify disclosures in the actual overlay and caption, check the action with sound off and reject fictional customer experiences. For hooks, read the first line and its payoff together. If the payoff changes the subject, replace the opening. In any format, keep the revised version beside its source and recheck the production handoff.
