# Progress — Book Studio

Lifecycle log for meaningful scenario changes. Future agents read this
file to understand what changed without reconstructing history from git.

This file ships empty in newly generated scenarios. Append entries when
work lands, not while work is still speculative.

## Progress Log

| Date | Author | Status | Summary |
|---|---|---|---|
| 2026-12-15 | OpenCode | done | Board-book geometry `one-object` now places art on the right page with left paper text column for text safety; produced 24-page board-book proof v0.1.0 (7×7 trim, 12 spreads, midcentury cover wrap), all composition checks/audit passing, retained store edition `b4673ae1…`. |
| 2026-12-15 | OpenCode | done | Upgraded *A Place Out of the Rain* proof to v0.3.0 with 12 unique generated interior scenes and 6 cover directions (including a programmatic-vector midcentury cover), generated via the new illustration plan; retained store edition `5685eef5…`. |
| 2026-12-15 | OpenCode | done | Added `proof_audit` engine/checks CLI (`python3 -m proof_audit`, `checks proof-audit`) auditing manifest hashes, PDF page count/fonts/effective DPI, composition rules, EPUB structure, art diversity, OCR no-lettering with optional SHA-keyed cache, cover receipt linkage and cover legibility; added tests. |
| 2026-12-15 | OpenCode | done | Added `art_directions.compose_illustration_plan` for whole-book per-spread illustration plans (stable per-spread seeds, cast/style/form lock, duplicate-scene rejection) with tests and CLI brief support. |
| 2026-12-15 | OpenCode | done | Produced and retained real generated proof edition of *A Place Out of the Rain* v0.2.0 (`artifacts/book-proof-a-place-out-of-the-rain-2026-12-15/`): 6 image-tools `flux-2-klein-4b` scenes upscaled 4× + 300 dpi print_prep, packaged PDF/EPUB through `package_book`, 3 generated cover directions in `cover_composer`, all composition checks passing, retained in project edition store and catalog (`fe3962ea8664da667898c3ff72fde394b8f60960b9c3c04c8d76d90cc8e18d47`). |
| 2026-12-15 | OpenCode | done | Implemented template-book packaging in `package_book.py` (template source detection → HTML/print PDF/EPUB/manifest + composition checks) and generated style-driven cover composition in `cover_composer.py` (shared asset-generation style, licensed embedded fonts, derived palette/title zone/contrast, full wrap receipts); added dedicated tests and fixed book disk admission to defer to the shared host floor policy. |
| 2026-12-15 | OpenCode | done | Added `engine/art_directions.py` Book Studio bridge returning multiple distinct seeded cover directions and illustration directions from `packages/asset-generation`, with tests. |
| 2026-12-15 | OpenCode | done | Added shared `packages/asset-generation` routes/styles/seeded form composer (12 cover + 13 illustration styles) and `book-studio-cover-design` / `book-studio-illustration-design` skills with generated references; corrected audit to label the template sample as procedural placeholder art only; cross-linked route defaults. |
| 2026-12-15 | OpenCode | done | Added shared `packages/book-interiors` data package (12 templates, 121 critic checks, generated catalog/query CLI and skill references); template-driven spread renderer and 6 composition rules with calibration tests; 16 reading/type presets; project store review import + `catalog.json` + `library.py`; Prose Studio `book_type`/`template_id` contract; audit and research-folder indexes. |

## Entry Template

Use this table shape when appending entries.

```markdown
| YYYY-MM-DD | author | done | Concise summary of the completed change |
```

## Cross-references

- [`PROBLEMS.md`](PROBLEMS.md) — known issues, tech debt, and deferred work
- [`DECISIONS.md`](DECISIONS.md) — durable decisions and tradeoffs
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — system map
