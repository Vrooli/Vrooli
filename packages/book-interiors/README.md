# Book Interiors

Shared, data-driven book-type guidance, page-system parameters, and critic checks.

This package is the repository-owned source for what a real book of each type looks like. Book Studio's renderer, its preflight critic, Prose Studio's writing bands, and generated skills all read this data. The research corpus (`~/.vrooli/research/library/book-interiors/`) is provenance only; runtime code never reads it.

## What lives here

| Path | Owner | Purpose |
|---|---|---|
| `templates/*.json` | this package | One parameter set per book type (13 types: picture-book, board-book, early-reader, chapter-book, novel, activity-workbook, exercise-workbook, prompt-journal, illustrated-nonfiction, comic-graphic-novel, manga, webtoon, interactive-lesson). |
| `critic-checks.jsonl` | this package | 128 page-level checks keyed to book types, layers, severities and the operator's complaints. `interactive-lesson` adds 7 checks for offline/no-eval delivery, direct answer routes, bounded choice feedback, writing space/retention, print companion validity, phone fit/navigation and accessibility. |
| `schema/` | this package | Shape contracts for templates and checks. |
| `bin/rules.mjs` | this package | Validation, catalog generation and query front door. |
| `catalog/` | generated | Deterministic summary of templates and checks. Regenerate with `generate`; CI checks drift with `--check`. |

## Query the data

```bash
node packages/book-interiors/bin/rules.mjs templates list
node packages/book-interiors/bin/rules.mjs templates get picture-book --json
node packages/book-interiors/bin/rules.mjs checks list --applies picture-book --severity blocker
node packages/book-interiors/bin/rules.mjs checks show small-picture-text-band
node packages/book-interiors/bin/rules.mjs stats
```

## Add a new book type or guidance

1. Add or edit a JSON file in `templates/` (or append a check to `critic-checks.jsonl`).
2. Run `node packages/book-interiors/bin/rules.mjs generate`.
3. Regenerate type-specific skill references:
   `node packages/book-interiors/bin/rules.mjs references generate --out scenarios/book-studio/skills/book-studio-book-design/references`
4. If the type is selectable in Prose Studio, run `node packages/book-interiors/bin/rules.mjs generate-prose-types --out scenarios/prose-studio/api/internal/prose/book_types.go`.
5. Run `node --test packages/book-interiors/bin/rules.test.mjs` and `node packages/book-interiors/bin/rules.mjs generate --check`.

No renderer, skill or prose code needs hand-editing for a new book type: the template drives its reference, page types, type preset, and applicable checks.

## Consumers

- `scenarios/book-studio/api/src/book_studio/engine/book_interiors.py` — template lookup, page-plan and type-preset inputs.
- `scenarios/book-studio/api/src/book_studio/engine/interactive_book.py` — structured lesson renderer/auditor for the `interactive-lesson` web-first + print companion type.
- `scenarios/book-studio/api/src/book_studio/engine/checks/composition.py` — automatic critic checks.
- `scenarios/book-studio/skills/book-studio-book-design/references/` — generated type-specific judgment guidance.
- `scenarios/prose-studio` — book type ids and writing bands generated into its contract.
