# Book library catalog

Generated 2026-12-16 from the project edition store (`~/.vrooli/data/vrooli/book-studio/editions`). Machine-readable copy: [`catalog.json`](catalog.json).

- **21 book groups / 75 retained editions / 10 imported exact rating records / 143 partial project assets / 23 owner `.deliverables` records**
- Exact ratings are copied into the store under `reviews/verdicts/` with SHA-256 provenance in `reviews/manifest.json`; exact owner `.deliverables` records/verdicts are joined for production-readiness state (`production_ready`, `review_state`, `primary_deliverable`, and factual `weekly_outcome`). Retained proof and interactive editions register automatically through `book_studio.deliverables` so they appear in the portfolio weekly report.
- **0 production-ready editions/books so far** — the operator threshold is `publish_as_is: true` on an exact edition (or explicit operator approval); no single title is picked in advance.
- Proof library view: Book Studio `/proofs` (API `/api/proofs`; derived cache store `~/.vrooli/cache/vrooli/book-studio/proofs`). Audit context: `/home/matthalloran8/Vrooli/artifacts/book-audit-2026-12-15/index.html`.

## Groups

| Book | Editions | Ratings | Latest retained | Notes |
|---|---:|---:|---|---|
| A Place Out of the Rain | 11 | 1 | 0.7.0-open-proof | Open-posture hillclimb v0.7.0 `84551fee…` keeps the twelve local image-tools cut-paper collage scenes and adds three newly generated square cover illustrations with the recurring Bea cast/mustard coat (cut-paper collage, gouache storybook, paper-cut children), licensed live type, recorded open guidance/deviations and audit PASS, unrated. v0.6.0 `e5e307cb…` introduced the AI cut-paper interior; cover 5 cut-paper collage remains the operator favorite from the earlier review. Earlier v0.5.0 gouache AI interior `e6663446…` retained as history. |
| A Place Out of the Rain Board Book | 1 | 0 | 0.2.0-generated-proof | 24-page 7×7 board-book proof `831ef88b…` with alternating art/paper page turns; v0.1.0 board edition has an open operator illustration finding; unrated. |
| A Season We Can Hold | 10 | 2 | 0.7.8 | Approved A2 cabin wrap 9/10 (2026-11-30); interior still needs whole-book rebuild. |
| Birding Field Notes | 10 | 5 | 0.9.3-publisher-packet | Operator 3/10 on 2026-12-01 complete; relative critic scores 6.8/7.2/8.0 on digital routes. |
| Five Minutes of Noticing | 8 | 1 | 0.9.4 | Operator 1/10. |
| Say It Clearly at Work | 14 | 1 | 1.0.0-interactive-lessons-then-practice | Operator 1/10 on static interior; commercial/O3 hold. Retained interactive v1.0.0 workbook curriculum (Unit 2 · Six for the road): interleaved-practice `35b3d7db…` and lessons-then-practice `1bbbe834…` — lessons, quizzes with answers only in Part 3 answer key, writing tasks, 8.5×11 print companion; structural/Playwright PASS, unrated. |
| Change a Plan Clearly | 1 | 0 | 0.1.0 | Unrated. |
| Tap, Tap | 4 | 0 | fixed-layout proofs | Unrated; print/reader evidence held. |
| Two Forms Three Readings | 2 | 0 | 0.2.0 | Unrated; editorial/table control proof. |
| Cover explorations | 0 | 0 | — | 12 cover assets in scenario partial material. |
| Production fixtures | 0 | 0 | — | 4 fixture assets. |
| The Small Weather Book | 3 | 0 | 0.3.0-generated-proof | v0.3.0 `b2adb8ac…`: natural-history-atlas theme matching cover 3; 8 new image-tools atlas plates; live-type SVG diagrams with captions/sources (water cycle, rising-air cooling, cloud families); checked technical text, glossary and further reading; cover 2 regenerated with richer deep-teal/amber colour; audit PASS, unrated. |
| Clear Notes at Work | 5 | 0 | 0.3.0-interactive-practice-first | Cover 1 preferred; Swiss v2 regenerated as clear navy-folder/cards/pencil/sticky-note still life. v0.3.0 `9ca1603b…` restructured print workbook curriculum (lessons → reviews/puzzle/writing → answer key) with richer pages and clean matter; interactive v0.3.0 lesson-first `8b00b3f5…` / practice-first `e5439eff…` with quizzes and separate answer key; audit PASS, unrated. |
| The Keeper of Small Rooms | 3 | 0 | 0.2.1-generated-proof | v0.2.1 `b6fc0e69…`: 32-page novel (~5.5k words, three chapters, plates); cover 2 landscape v2 refined with a two-line right-aligned serif title in the sky and no panel; cover 1 operator called production-ready; clean back matter; audit PASS, unrated. |
| The Lantern Hour | 1 | 0 | 0.1.0-generated-proof | New adult prompt journal `61a7e9a1…` (24 pp, 8 spreads): prompts, a resting page, writing lines, editorial ink-line spot illustrations; 3 generated cover directions (quiet-journal, paper-essay, botanical-herbarium); PDF+EPUB/EPUBCheck, audit PASS, deliverable registered, unrated. |
| The Map in the Margins | 1 | 0 | 0.1.0-generated-proof | New illustrated chapter book `8a3de94a…` (32 pp, 12 spreads, two-chapter mystery): chapter openers, tinted/text/spot spreads, double-spread centre art, four watercolor-ink plates; 3 generated cover directions (mystery-thriller, family-adventure, graphic-novel); PDF+EPUB/EPUBCheck, audit PASS, deliverable registered, unrated. |
| How a Street Works | 1 | 0 | 0.1.0-generated-proof | New illustrated nonfiction field guide `c1d44dff…` (24 pp, 8 spreads): isometric street plates, two live-type SVG schematic diagrams with captions/sources, activity and reference spreads; 3 generated cover directions (engraved-classic, dark-deco, midcentury-modern); PDF+EPUB/EPUBCheck, audit PASS, deliverable registered, unrated. |

| Rain Collage | 0 | 0 | — | Partial assets from the rejected vector collage interior (no retained edition); collapsed with partial/fixture groups in review. |
| Rain Collage Ai | 0 | 0 | — | Partial assets for the v0.6.0 AI cut-paper collage interior; edition retained under A Place Out of the Rain. |
| Weather Atlas | 0 | 0 | — | Partial assets for the v0.3.0 natural-history-atlas interior; edition retained under The Small Weather Book. |
See `catalog.json` for every edition ID/hash, format, page count and exact rating record.
