---
name: "book-studio"
description: "Choose the right Book Studio route to take a book idea to a retained, reviewable edition: which type, which design skill, which proof, and which review or quality ledger to read."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["book", "edition", "cover", "proof", "review", "print", "workbook"]
  icon: "book-open"
  status: "active"
  revision: 1
  createdAt: "2026-12-17T00:00:00Z"
  updatedAt: "2026-12-17T00:00:00Z"
  requires:
    scenarios: ["book-studio", "prompt-manager"]
    commands: ["book-studio", "python3 tools/assessment/assessment.py"]
  origin:
    kind: "authored"
---
## Tools focus: Book Studio

Pick the smallest route that produces a retained, reviewable edition. A retained edition is the book's home; every
review reads that exact edition. The operator approves an edition; the studio does not pick one title for him. Read the
[improvement skill](../book-studio-improve/SKILL.md) when a finding is open rather than a book is wanted.

### Use a commission

Research first by default. Record comparable books, evidence gaps and resulting decisions before outlining. Respect the saved `research` choice of `first` (public queries), `local` (on host) or `provided` (supplied material only). Creative freedom uses `posture` with `strict`, `adaptive` (default) or `open`.

Read saved work with `book-studio quality requests --json`. Match the brief and exact source edition. Use the saved prompt and check its skill revisions against `book-studio quality resources --json`. If a revision has changed, recompose and retain a new request before crediting that source. Prepare a new one with `book-studio quality commission request.json --mode save --json`. For example:

```json
{"purpose":"book","brief":"An illustrated guide to the first ten minutes of a bird walk","reader":"A first-time birder at a city window","type":"prompt-journal","route":"field","cover":"natural-history-atlas-cover","posture":"adaptive"}
```

Use `purpose: study` to isolate a practice comparison. Choose the method, optional cover, illustration and interactive ids from resources. Open evidence for the specific edition and test outstanding concerns from sibling versions. For PDF credits include the saved `request_id` and an explicit `applied_skills` array of only the skill ids actually used. The ledger binds these to the saved revisions. Leave unrelated suggestions out. Saving a request never runs an agent or approves an edition.

### Choose a destination

Run `book-studio concepts list --json` and take the next unresolved reader need from a production brief. Resolve `book-studio quality prompt --edition <featured_edition_id>` before revising. For a new work register its stable concept key in `config/portfolio.json` under `production_briefs`. State the reader, complete arc or task, expected extent and a concrete acceptance test. Plan the whole manuscript and verify its ending, middle and navigation against that brief. A short format can be complete. A trial chapter, style sheet or export check belongs in `book-studio concepts list --library` until it has its own production commitment. Preserve the key when promoting an example so cover choices and criticism follow it.

### Credit each retained PDF

Use `book-studio editions intake-pdf file.pdf --credits credits.json`. For an existing PDF use `book-studio editions credits <edition-id> --credits credits.json`. Supply a complete sheet with a source and a row for each actual contribution. For example,

```json
{"source":"Production run receipt and PDF producer metadata","tasks":[{"task":"page layout","agent":"Codex","execution":"ReportLab","model":null}]}
```

Record writing, illustrations, layout and rendering separately when applicable. Use the actual execution route and exact model ID where verified. Leave unknown model IDs null. A harness or renderer name belongs under agent or execution. Check `book-studio quality snapshot <edition-id> --json` under `recipe.credits` and compare `quality trust --json` by agents, executions and task_models. Edition scores are contextual evidence. Never infer a contributor rating from one.

### Choose a route

- [S1] **A standard book from a brief.** Read [`book-studio-book-design`](../book-studio-book-design/SKILL.md), choose
  the type (`node packages/book-interiors/bin/rules.mjs templates list`), and build through the engine. [S1] **A cover.**
  Read [`book-studio-cover-design`](../book-studio-cover-design/SKILL.md) and generate directions from the shared
  styles and routes. [S1] **Interior art.** Read
  [`book-studio-illustration-design`](../book-studio-illustration-design/SKILL.md). [S1] **A web-first workbook or
  lesson.** Read [`book-studio-interactive-design`](../book-studio-interactive-design/SKILL.md).
- [S2] **From an existing manuscript or PDF.** Import it (`book-studio editions ...`), then anchor notes to exact pages
  or blocks and build a revision. Use `book-studio editions anchors <edition-id>` to see what a note may attach to.
- [S3] **Release a finished edition.** Read [`book-studio-release`](../book-studio-release/SKILL.md) once the operator
  marked that exact edition production-ready in its owner `.deliverables` record.

### Review and quality

- Upload review files with `book-studio quality attach <edition-id> --file <path>`, then pass the returned id to `quality add --attachments`. Use the CLI for supported Book Studio operations instead of calling its HTTP endpoints directly.
- [S1] The cross-studio number and the routed worklist come from the shared engine, not from Book Studio:
  `python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> worklist --json`. Act on its owner
  with the [improvement skill](../book-studio-improve/SKILL.md).
- [S1] Book Studio's own production findings live in its quality ledger: `book-studio quality check <edition-id> --json`,
  `book-studio quality findings`, `book-studio quality flags`, `book-studio quality trust --json`. Use it for
  composition checks; use the assessment worklist for cross-studio routing.
- [S1] An edition is production-ready only when the operator's exact-edition verdict says so. A passing check is not an
  approval.

### Safety and limits

- Retained editions are immutable. A change is a new edition; register a new deliverable version for it.
- Keep private operator details out of a proof. The operator's ratings and words live in the owner `.deliverables`
  record, not in the book.
- Do not mark your own fix verified; re-run the worklist or `book-studio quality check` and read the result.
