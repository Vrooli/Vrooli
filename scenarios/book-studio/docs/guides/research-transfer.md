# Research findings for Book Studio

This guide transfers the research results that change Book Studio's product
contract. The full source index and exact primary source paths remain in the
[niche-book production index](/home/matthalloran8/.vrooli/research/topics/niche-book-production/knowledge/INDEX.md).

## What the evidence says

- Existing proof establishes edition import, comparison, notes, replacement,
  selection, and download. It does not establish a complete brief-to-book
  authoring path. Source: `knowledge/REFERENCE-PARITY-AUDIT-2026-12-02.md`,
  “Book Studio”.
- A book is accepted as a whole edition: cover, every page or spread, PDF, and
  EPUB. Reviewers must be fresh and calibrated; inspect all final pages, test
  the reader's task, and require zero unresolved critical defects. Source:
  `knowledge/BOOK-QUALITY-BENCHMARK.md`, “Quality gate”.
- A workbook's page system should follow the task. A field journal should make
  contents, worked example, recording, retrieval, and index work together.
  Illustrated pacing must be reviewed across page turns. Sources:
  `knowledge/REFERENCE-PARITY-AUDIT-2026-12-02.md`, findings for A Season We
  Can Hold, Birding Field Notes, and A Place Out of the Rain.
- Exact user ratings bind to exact versions. The Birding observation form
  `0.5.3-page-66` was scored 3 and marked revise for being basic and confusing
  out of context. The cabin wrap `a2-private-proof-2026-11-30` was approved at
  9/10. The Dec 8 exact complete-book ratings were A Place Out of the Rain 1,
  Birding 3, Five Minutes of Noticing 1, and Say It Clearly at Work 1; their
  verbatim notes and exact paths are in the index. Birding digital critic
  versions scored 6.8, 7.2, and 8.0 in separate reviews; these are relative
  critic scores, not operator approval. Sources: `knowledge/INDEX.md` rating
  table and each exact `verdicts/*.json` path listed there.
- Niche demand remains unproven. Reviews with ambiguous item identity or
  lineage, competitor ranks, and conditional print-only margins do not prove
  candidate task fit, sales, or profitability. Source:
  `knowledge/NICHE-METHOD-EVIDENCE-20261124.md` and the latest NB2 checkpoint.

## Production recipes to preserve

1. Freeze audience, reader task, format, length, output formats, reference
   editions, and rubric before generation.
2. Compare complete versions against matched professional peers. Use fresh
   genre, production, and intended-reader critics; collect individual scores
   before discussion. Do not pass a version with a critical defect.
3. Run a fresh creator through brief, preset, preview, two substantive edits,
   undo, content revision, resume, and export. At least four of five should
   succeed without coaching or source edits.
4. Measure generation, review, rendering, creator time, machine cost, and
   failed attempts separately. The published latency and savings goals are
   targets until they have a representative sample.

Source: `knowledge/BOOK-QUALITY-BENCHMARK.md`.

## Version pins and source ownership

BK-24 preserves exact rated versions at
`/home/matthalloran8/.vrooli/data/vrooli/book-studio/editions/bk-24-pinned-artifacts/`.
The adjacent `bk-24-pinned-artifacts.json` records each source path, hash, and
archive path. The preservation verifier is
`scenarios/book-studio/api/tools/preserve_pinned_artifacts.py`; the 2026-12-11
verification reported 419 files and 54 resolving portfolio links before the
four Dec 8 operator ratings were added to its scope. The verifier now includes
run-local rated versions, their manifests, and referenced outputs. Keep any
future rating attached to its exact version and exact output hash.

Book Studio owns the authoring/review experience and scenario contract. Its
renderer owns deterministic layout and export. Prose Studio owns structured
drafting and revision. Research remains evidence and source provenance, not a
second production runtime. The renderer migration is still open; see BK-13 and
BK-23 in `.vrooli/work/design-capability-maturation/CHECKLIST.md`.
