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
