# Write, revise and return to a piece

Choose **New** to start with blank text, paste a draft or describe what to write. You can write and revise manually without a model, account or training set.

## Bring in a draft

1. Choose **Import** in Library or **Import a file** in New.
2. Choose a Word, PDF, UTF-8 text, Markdown or Content Desk JSON file. Word and PDF files go to the local Prose Studio service for text extraction; the receipt states what was omitted.
3. Check the extracted text, receipt, title, format, project, private brief and private source. For a Markdown or text file, a leading `# Title` becomes the title.
4. Check omissions. Word and PDF import returns editable text only and warns that tables, links, footnotes and tracked changes need checking; layout, images, comments, headers and footers are omitted. A scanned PDF with no editable text fails instead of saving. Content Desk JSON reads only the project name, title, channel and body and creates an independent copy with no return link. Text and Markdown reject invalid UTF-8, NUL bytes and blank files.
5. Check chapter boundaries before saving. **Split at headings** splits Markdown at `# ` headings, or at `## ` chapters under one `# ` document title; a nonblank preamble before the first `## ` stays a piece of its own. Headings inside fenced code blocks are ignored. Numbered headings such as `## 1. Biennial` stay as chapter titles. Clear any piece you do not want; the save button shows how many pieces will be added.
6. Choose **Import privately** (or **Add one piece** / **Add N pieces**). Unsaved intake text is saved privately as a draft. Importing does not start a model run.

Use **Needs review** to find unfinished work. Open a card to continue writing or use its menu to manage the outline, appearance and archive. Search inside the Library for titles. The search icon also finds passages and private notes. Use the saved versions search to locate an earlier draft.

## Compare a change

1. Open a piece and choose **Give feedback**. Select a passage first to limit the scope. A repeated passage needs more context.
2. Describe the issue and why it matters. **Save feedback** keeps the note without calling a model. To compare your own revision, edit the proposed text by hand and choose **Review changes**.
3. For technical documentation, opt in to **Technical documentation rewrite** before choosing **Suggest changes**. It is a generated whole-piece rewrite only, for documentation that must keep facts, steps, numbers, code, links and privacy wording exact; leave it off for ordinary drafts. It clears any passage scope. If the model declines because the draft already reads clearly, or the server rejects an edit that changes material detail, the message appears beside the form, no proposal is saved and the original draft stays intact. Review the proposed sentences, reasons and benefits in the comparison, then accept only the edits you want. Its checks are mechanical, not a factual review: verify every claim and step against the visible numbered sources before use. If the draft is already clear the model may propose no edits; ask for a specific sentence or use the general route instead.
4. Toggle individual edits and read the preview. **Accept changes** creates a revision. Open **Versions** to inspect or restore an earlier one. A restore makes a child revision and preserves subsequent work.
5. If another tab saved first, keep both versions while you reconcile them. Download the working text before leaving if the service cannot save. Reopen the piece to check the last confirmed server copy.
6. Use **Proof** and final read to record a private decision. A linked deliverable has its own review authority. A private decision neither publishes work nor resolves another reviewer’s flags.
7. In **Export**, check the order and choose the current piece or manuscript. The clean copy excludes private notes and history.

## Recheck a citation after editing

In **Brief**, add one excerpt per line under **Private facts, excerpts and sources**. Start with `[1]`, then `[2]`, up to 64. Put the same numbers beside claims in the manuscript, before the final punctuation. Attaching a public excerpt assigns the next available number when the existing list is consecutive. Keep the address and receipt with the excerpt. A URL alone provides no wording to compare.

In **Checks → Facts**, read a flagged sentence beside its cited passage. Sources attached to the brief are visible with their URLs and excerpts; keep the source material and review its limitations before relying on a check. Choose **Revise**, review the change, accept it and reopen **Facts**. The comparison uses the current text and the current brief. **Original evidence** still describes the earlier saved draft. Clearing a source removes that passage from the current comparison. Always check the cited material before release.

The local check looks for overlapping words, numbers and negation in a single sentence. It also flags some English claims that infer equivalence from a lack of statistical significance. It can miss a reversed relationship or flag an accurate paraphrase. It cannot evaluate the quality of a study. Keep multiline extracts together in the original source and put the relevant sentence on the numbered line for comparison.

**Sources** also lists **Links in this draft**, read from the current text. They are unverified and nothing is fetched or requested; check each address and copy the exact link before relying on it.

## Check conflicting details

Open **Checks → Continuity** in a project with at least two pieces. Read the highlighted excerpts together. **Revise** changes the passage in the current piece after you review and accept the change. To change the other passage, choose **Read & edit related piece** first. If the difference is deliberate, choose **Keep with reason**. Both pieces share the same private note. You can reopen it from either side. Studio checks both pieces when it saves a continuity decision. If either changed, reopen the comparison and read both passages again. If the connection drops after the note was added, the note stays open until the decision succeeds.

**Facts** compares the draft with the material attached to its brief. **Continuity** compares the draft with other pieces in the project, excluding cut pieces. Both look for clock times and some English ages and plural counts, comparing up to 12 mentions per subject on each side. All clock times form one group. Check who is speaking and when the scene takes place. Two different times may describe separate events. For a detail the checks miss, select the passage and add a linked note in **Notes**.

## Compare a manuscript with a plan

Open **Check against a plan** under **Checks → Continuity** and load a plan JSON file from this device. The file needs a title, continuity and ordered chapters with titles.

**Instant plan comparison** runs without a model before any semantic check. It compares the active project manuscript with the plan on this device. If the loaded copy no longer matches the active outline, choose **Refresh manuscript** before trusting it. Chapter titles match after trimming; either side may carry a leading `N. ` prefix only when `N` is that plan chapter's 1-based number, so a numbered heading such as `## 1. Biennial` matches planned chapter 1 `Biennial`. Matches must be unique. Findings cover missing, extra, ambiguous or out-of-order chapters, word counts outside `minWords`/`maxWords`, missing literal anchors, repeated long passages across chapters and repeated three-word chapter openings.

**Semantic chapter check** is an explicit local-model action. Choose **Check plan** to send only the current chapter in the editor and the plan to your local server; other chapters stay on this device and are not sent. The plan chapter must match the current piece title uniquely by the rule above. Nothing is sent or stored before you choose the button, and the check stores nothing and uploads nothing. Results clear when the plan or current chapter changes. Findings show the manuscript and plan excerpts with chapter, field and line locations within the current chapter, severity, and a count of suggested findings omitted when their quotes cannot be verified or an independent local countercheck declines to confirm them.

The two checks have different limits. The instant comparison is mechanical: title matches, word counts, case-sensitive literal anchors and repeated text are exact tests, but they do not judge plot, meaning, prose quality or completeness. The semantic check asks a local model for direct contradictions between the cited chapter and plan; it can miss issues or propose a false one, and its quote check proves only that the cited text exists, not that the claimed contradiction is real. Neither check grades prose, proves completeness or accepts the work. A person decides.

## Download a clean copy

Open **Export** on a piece. Choose the piece or **Entire project**, then check the preview. **Copy** puts the plain text on the clipboard. A single piece starts with your text. A project adds chapter titles in the current outline order and omits cut pieces. Add public citations to the text itself. Briefs, check results, separate source records, feedback and version history stay private.

| File format | What you receive |
| --- | --- |
| Plain text | UTF-8 with the original wording and line breaks. Project chapters use a ⁂ separator. |
| Clean text (.txt) | Opt-in readable UTF-8 text for pasting into email, social posts or other plain-text fields. Use preview and **Copy** to check it before downloading. Headings, emphasis, link notation, blockquote markers and table dividers are removed; links keep their label and address, tables become tab-separated rows, and code stays literal. Project chapters use the same titles and ⁂ separator as Plain text. |
| Markdown | UTF-8 source with level-one project chapter headings and horizontal rules between chapters. |
| Word | Editable DOCX with styles for headings, body, quotations and code. Project chapters start on new pages. |
| PDF | The same layout rendered by local LibreOffice, with numbered pages. Check the paper size before printing. |
| EPUB | A reflowable book with linked chapter navigation. Enter a language such as `en`, `ar` or `ja`. Leave `und` for unspecified. |

Clean text keeps paragraph breaks, bullets, ordered steps, Unicode, fenced and inline code, and ambiguous prose such as math expressions, identifiers and bare URLs. Links keep the label and exact address as `Label (address)`; relative links stay as readable text and nothing is fetched. Plain text and Markdown remain byte-exact source, so choose one of them when you need to keep the notation.

Word, PDF and EPUB recognize hash headings, bullets, quotations, pipe tables, triple-backtick code blocks, asterisk emphasis, explicit page breaks and inline Markdown links. Use Markdown to keep the exact notation. Images and embedded HTML are not rendered. Nothing is fetched from a link. Check tables, citations and technical notation in the downloaded file.

The desk freezes selected versions before rendering. If a piece changes, refresh and review the preview again. If rendering fails, the snapshot remains available. Retry or choose another format. A download does not publish a piece or update its source.

For API clients, obtain the clean handback first. Send only reviewed material to `POST /api/v1/formats/export`. The request accepts `format` (`txt`, `plain`, `md`, `docx`, `pdf` or `epub`), `title`, optional `language` and `chapters` containing one to 1,024 ordered objects with `title` and `text`. Omit a chapter title to avoid adding a heading. The classic single-text request uses `text` instead of `chapters`. `plain` is the opt-in Clean text format; it returns `text/plain; charset=utf-8` as a `.txt` attachment and uses the same chapter titles and ⁂ separator as `txt`. `txt` and `md` remain byte-exact source. The JSON request and formatted body each have a 20 MiB limit. Never save an error response as a document.

## Use the same library from the CLI

Run `prose-studio write desk help` for syntax. All results are JSON. The `request` operation with `--events` prints one JSON line per observed status change. Its timeout ends observation only.

| Operation | Input and result |
| --- | --- |
| `list`, `search` | Use `--q` for text. List also accepts `--status review` and `--cursor`. Use a piece ID from the result. |
| `open`, `versions`, `requests` | Use `--piece` for the working generation, saved revision IDs and request history respectively. |
| `feedback` | Supply `--piece`, `--message`, `--generation` and a fresh `--key`. Add `--passage` for a unique span or `--save-only` to skip inference. Add `--route instructional` for a whole-piece technical documentation rewrite of a nonempty draft; it cannot be combined with `--passage`, `--save-only` or a manual candidate. A declined or rejected rewrite saves no proposal and leaves the draft unchanged. |
| `request` | Use `--request` with the returned ID. A failed or interrupted request leaves the working copy intact. |
| `diff` | Give the piece, request and generation. Repeat with `--select` and comma-separated hunk IDs for a partial preview. |
| `accept` | Supply the request, generation, preview token via `--token`, same version and selection, and a fresh key. Reopen to verify the text. |
| `restore` | Supply the piece, current generation, key and earlier revision ID via `--revision`. |

Reuse a key only when retrying an identical operation after a lost reply. On conflict, fetch the current generation and compare again. Never send an unchanged acceptance token with a different selection.

## Operate and recover

The studio uses one private installation per owner. Browser preferences can be local to the device. The server owns manuscripts, notes, versions, sets and requests. Read [desk storage and rollback](../operations/DESK.md), [settings and private backups](settings.md), and [writing with saved evidence](writing-desk.md). An installation backup and a portable library copy have different uses. Keep the installation backup before a migration.

The build setting `VITE_PROSE_DESK=off` returns the root to the classic editor. `VITE_PROSE_TRAINING=off` directs training visits to integrations. Neither choice deletes records. Paid operations require independent authorization and verified settlement. Keep them unavailable until their owners confirm support.

## Release checks

Use a fresh directory for the browser fixture. Build the UI into its `dist` subdirectory and set `PROSE_BROWSER_TEST_DIR` to that directory when running `go test -timeout 1h -count=1 -run '^TestBrowserDesk$' .` from the API directory. The test publishes a loopback address in `url`. Removing that file ends the test. The database is disposable. External services may still be discoverable. Use fictional text, never a real browser grant, purchase or publication.

Verify URL and selection restoration, refresh during comparison, rejection of stale writes, numbered heading import, instant plan comparison before the local semantic check, clean download bytes and archive recovery. Compare the shelf, editor, versions, training and settings at desktop and phone widths. Check denied storage and reduced motion. Run the full scenario suite through Test Genie and follow its reported wait command. Test receipts for a planned adapter prove preparation only. Verify actual training, held-out comparison, canary, detachment and resource release independently before enabling a new voice.
