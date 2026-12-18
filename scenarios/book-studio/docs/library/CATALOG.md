# Book library catalog

Generated 2026-12-16 from the project edition store (`~/.vrooli/data/vrooli/book-studio/editions`). Machine-readable copy: [`catalog.json`](catalog.json).

- **18 book concepts / 80 retained editions / 10 imported exact rating records / 158 partial project assets / 28 owner `.deliverables` records**
- Exact ratings are copied into the store under `reviews/verdicts/` with SHA-256 provenance in `reviews/manifest.json`; exact owner `.deliverables` records/verdicts are joined for production-readiness state (`production_ready`, `review_state`, `primary_deliverable`, and factual `weekly_outcome`). Retained proof and interactive editions register automatically through `book_studio.deliverables` so they appear in the portfolio weekly report.
- **0 production-ready editions/books so far** — the operator threshold is `publish_as_is: true` on an exact edition (or explicit operator approval); no single title is picked in advance.
- Proof library: API `/api/proofs` (24 proofs; derived cache store `~/.vrooli/cache/vrooli/book-studio/proofs`), shown in the concept view of the Concepts (`/concepts`) and Review (`/review`) sections (cover directions, reader, feedback, collapsed production record), with the cross-book quality ledger at `/review/ledger`. Audit context: `/home/matthalloran8/Vrooli/artifacts/book-audit-2026-12-15/index.html`.

## Groups

| Book | Editions | Ratings | Latest retained | Notes |
|---|---:|---:|---|---|
| A Place Out of the Rain | 13 | 1 | 0.9.0-open-proof | Open-posture hillclimb v0.9.0 `4f0a4f03…` rewrote the 12-spread read-aloud narrative, raised picture-book story typography to 24pt from data, removed the renderer spot skip so every text page has an arch-window spot and accent rule, kept 12 unique image-tools collage scenes and recomposed three consistent-cast covers; audit PASS, unrated, linked as fix candidate for operator finding `59cf7117…` awaiting exact-edition re-review. v0.8.0 `ae410b2f…` and earlier editions remain history; cover 5 cut-paper collage remains the operator favorite. |
| A Place Out of the Rain Board Book | 3 | 0 | 0.3.1-open-proof | Open-posture hillclimb v0.3.1 `ae5062ab…` (28 pp, 7×7): cut-paper collage interior scene set matching the preferred direction, 12 integrated 26pt board text panels, complete matter, three cover directions at 7×7 trim with licensed live type and corrected single back-cover byline, audit PASS; linked as fix candidate for operator finding `3c39fe89…` awaiting exact-edition re-review. v0.1.0/v0.2.0 remain history. |
| The Very Best Puddle | 1 | 0 | 0.1.0-generated-proof | New early-reader category proof `e02b6e2a…` (32 pp, 12 spreads): original decodable sharing story, 12 unique local image-tools gouache scenes with consistent Mango/Pip cast, 40pt early-reader text pages with oval balloon wash, read-together/word-list/talk-about-it matter, three generated cover directions (mid-century, bright activity, gouache storybook) with licensed live type; PDF+EPUB/EPUBCheck, proof audit PASS, deliverable registered, unrated. |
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

See `catalog.json` for every edition ID/hash, format, page count and exact rating record.
