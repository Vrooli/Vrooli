# Exercise workbook (school, ESL, adult, test prep)

Type id: `exercise-workbook` · audience: older students and adults · reading level: `workbook` · source: `templates/exercise-workbook.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get exercise-workbook --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `lesson` | lesson page | most pages | Heading tab, definition box, example, exercises. |
| `review` | review page | every 3rd-4th unit | From earlier content. |
| `puzzle` | puzzle page | every 3-5 pages | Breaks the drill. |
| `answer` | answer key | back matter | Mirrors the exercises. |

### Sequence rules
- **drill-puzzle** — A drill run is followed by a puzzle.
- **read-do** — A read page and a do page are linked.

### Randomise within invariants
- **unit shape** (`pagination and sequence.unit_shape`) — choices ["3-page lesson","4-station unit","ten-block chapter"]
- **review interval** (`pagination and sequence.review_cycle`) — range [3,4]
- **accent hues** (`colour roles.accent_cycle`) — choices ["author a five-hue cycle per book"]
- **instruction size** (`type chassis.instruction.pt`) — range [8,10]
- Invariant **key-mirror** — answer key mirrors exercise order
- Invariant **floor-25** — no page under 25 % full

## Design parameters

### trim, margins and print
- **trim_in**: 8.5 x 11 (estimate)
- **inside_margin_in_by_pages**: {"24-150":0.375,"151-300":0.5,"301-500":0.625}
- **min_type_pt**: 7

### pagination and sequence
- **unit_module**: blocks in fixed order: tab, definition box, example, exercises
- **unit_shape**: {"Scholastic":"24 lessons of 3 pages","Evan_Moor_STEM":"14 units of 4 stations","Story_of_the_World":"42 chapters of 10 blocks"} — pick one shape and keep it; do not mix
- **review_cycle**: every 4th lesson (Wordly Wise 1-4, 5-8 ...)
- **scope_and_sequence**: a table in the front matter
- **language_unit_order**: recognition, retrieval, comprehension, production
- **response_types**: {"min":6,"never_neighbours":true}
- **tiny_vocabulary_many_games**: about 40 exercise types from 25 nouns, 6 colours, 3 prepositions (Oxford) — example, not a target
- **min_page_fill_pct**: 25

### art and text placement
- **art_or_graphic_share_pct**: {"exercise_page_floor":30,"answer_page":0} (estimate) — art, scene, puzzle graphic or prop; Usborne exercise spreads 30-40 %
- **text_block_max_pct**: 40
- **answer_space**: sized to the task shape; ghost example on item 1
- **word_bank_placement**: per item
- **self_check_built_in**: true
- **wet_media_instruction**: pencil and paper instruction when using wet media
- **reference_tables**: designed objects, not pasted tables

### type chassis
- **instruction**: {"sentences":1,"pt":[8,10],"width_pct_of_page":[40,55]}
- **face**: one text face; Andika class for children, Literata class for adults
- **two_voices**: child text and adult text in separate places

### colour roles
- **colour_by_subject_band**: true
- **accent_cycle**: {"length":5,"neighbour_repeat":"never"}
- **role_boxes**: true
- **hazard**: one accent

### devices and furniture
- **cast**: none required; a voice and a system instead (adult and older-student books)
- **icons**: task-type icons at section heads; spot icons
- **numbered_badges**: true
- **header**: tab plus numbered header; name and date line
- **folio_and_footer**: per the conventions; extra line pinned to the foot
- **front_matter**: how to use; materials list; parent letter or pronunciation front where relevant
- **answer_key**: mirrors the exercises: order, headings, page numbers; cites both ways
- **closing_object**: certificate or checklist

## Weak forms to reject
- Weak: Dense text pages with 90 % blank and 1-2 lines orphaned. Instead: no page under 25 % full; questions never split from the passage.
- Weak: One chassis for every book. Instead: a unit module of fixed order per workbook.

## Critic checks (29 apply; 18 blocker/high)

### `workbook-inline-figure-only` (high, derived threshold, automatic)
Workbook and nonfiction pages are not an inline figure with a caption below.
- Pass: under 40 % of figures are inline or half with a caption below; the rest are scene, spot-on-colour, labelled-drawing or full-art placements
- Measure: source data (figure placement and caption position per section)
- Fix: add page types and placements from the template; stop defaulting to `inline`
- Evidence: 07/machine-layout-failure-modes, 08/picture-first-text-second, 06/art-share-by-page-type

### `footprint-repeat-3` (blocker, automatic)
The art footprint changes: it is never identical on three consecutive spreads.
- Pass: no run of 3 or more consecutive spreads with the same quantised footprint
- Measure: PDF geometry
- Fix: rotate through the template page types; spend the 2 to 4 event spreads where the story changes
- Evidence: 01/weak-form-check-list, 01/spread-class-sequencing, 02/weak-one-box

### `page-type-variety` (high, mixed)
The book uses the page types its template names, in their stated proportions.
- Pass: a 12-spread picture book uses at least 3 types (a home family plus event and wordless spreads); a comic uses three-tier, splash and wordless-run pages; a workbook uses colouring, activity, scene, puzzle and review pages; a nonfiction book uses hero, modular, map or timeline and activity spreads
- Measure: source data (page-type tags from the page plan) cross-checked by vision model for books without tags
- Fix: generate the page plan from templates/<type>.json and keep its sequence_rules; never one chassis for every page
- Evidence: 01/book-form-families, 03/splash-budget, 06/page-type-ratio, 08/dense-sparse-hero-alternation, 07/frame-repeats-content-varies

### `same-chassis-every-page` (high, derived threshold, automatic)
Pages do not all share one text frame, one heading style and one colour.
- Pass: at least 3 distinct tuples per 12 pages in a picture book or workbook; page ground colour changes at least once every 4 pages in a workbook; machine layout is exactly one tuple
- Measure: colour stats plus PDF geometry
- Fix: give each page type its own frame; vary ground colour by beat
- Evidence: 07/machine-layout-failure-modes, 01/ground-colour-per-beat, 06/page-types-as-design-variable

### `book-feels-designed` (high, vision-judgment)
A reviewer who flips the book sees the form of its type, not a generic document.
- Judgment: Compare the 12 pages with the named type. Would a person who owns real books of this type recognise it? Fail on: the same box and the same text position on most pages, no variation of ground or scale, no cast or device, headings in one style throughout. Pass needs a visible home layout plus at least two clearly different event pages.
- Measure: vision model with 12 sampled page images plus the template id
- Fix: revisit the page plan and the five levers (cast, colour system, art or scene pages, rewards, voice)
- Evidence: 07/five-levers-of-love, 01/what-the-weak-form-does, 03/fake-page-failure-checklist

### `workbook-colour-system` (high, automatic)
A colour or icon system encodes meaning and repeats in at least three places.
- Pass: at least one system (difficulty, subject, task type) repeated in 3 or more places, e.g. contents, legend and every title band; accent cycle of 5 with no neighbour repeat
- Measure: source data (system definition and usage count) plus colour stats
- Fix: define the difficulty or subject system in the template and apply it to contents, legend and bands
- Evidence: 07/love-audit-checks, 07/difficulty-three-icons-three-colours, 07/colour-must-encode-something, 07/accent-cycle-never-repeats

### `workbook-no-bare-draw-box` (high, automatic)
No answer space is a bare white rectangle.
- Pass: 0 bare blanks; every blank is a prop (scroll, frame, chest, magnifier, cut-out oval), a labelled box or a ghosted example
- Measure: colour stats (empty rectangle detection) plus source data
- Fix: make the answer space a prop that takes 40 to 60 % of the page
- Evidence: 07/love-audit-checks, 06/answer-space-is-a-prop, 07/blank-is-the-point

### `workbook-response-types` (high, automatic)
The book uses many response types and does not repeat a type on consecutive pages.
- Pass: at least 6 distinct types per book (12 to 15 in a 24-page lesson set); never the same type on consecutive pages unless it is the anchor type
- Measure: source data (exercise section kinds)
- Fix: draw from the response-type bank; apply the no-neighbour rule
- Evidence: 07/love-audit-checks, 06/response-type-count, 07/no-neighbour-repeat

### `workbook-page-fill-floor` (high, automatic)
No page is under 25 % full by overflow.
- Pass: every page at 25 % or more unless it is a deliberate section break; no page with 1 to 2 lines and 90 % blank
- Measure: colour stats (non-white fraction per page)
- Fix: rebalance the flow; merge or fill the page with the answer-space prop
- Evidence: 07/love-audit-checks, 06/no-orphan-pages-check

### `workbook-art-share-floor` (high, automatic)
Art, scene, puzzle graphic or answer-space prop takes at least 30 % of an exercise page.
- Pass: 30 % or more on exercise pages; 45 to 60 % on colour spreads; 70 % or more on scene and lesson pages; under 5 % is the weak form
- Measure: colour stats plus PDF geometry
- Fix: enlarge the art or the prop; use scene pages at unit openers
- Evidence: 07/art-share-floor, 06/art-share-by-page-type, 07/love-audit-checks

### `imprint-type-size-print` (high, automatic)
Imprint and credit type still meets the 7 pt print floor.
- Pass: at least 7 pt on every text span (the imprint is 5 to 7 pt in the corpus, so on KDP files the floor wins)
- Measure: file metadata
- Fix: raise to 7 pt
- Evidence: 10/min-7pt, 02/imprint-type-size, 01/imprint-spread, 10/credit-line-size-vs-7pt

### `workbook-print-ink-and-margins` (blocker, automatic)
KDP bleed trigger and margins hold for image pages.
- Pass: any edge-touching image means bleed for the whole file; art scaled to the bleed; inside margin 0.375 to 0.875 in by page count; outside, top, bottom at least 0.25 in (0.375 with bleed)
- Measure: file metadata (TrimBox, BleedBox) plus PDF geometry
- Fix: enable bleed for the file or pull art inside the margins
- Evidence: 06/kdp-bleed-trigger-is-image-pages, 06/kdp-scale-art-to-bleed, 06/kdp-margin-minimums, 10/inside-margin-by-page-count, 10/bleed-all-or-nothing

### `print-trim-bleed-box` (blocker, automatic)
Trim and bleed boxes match the declared trim and bleed.
- Pass: page size is trim plus 0.125 in wide and trim plus 0.25 in tall when bleed is used, or exactly trim when it is not; the whole file is one or the other
- Measure: file metadata (as checks pdf.trim_geometry)
- Fix: regenerate the PDF at the template trim
- Evidence: 10/bleed-amount, 10/bleed-all-or-nothing, 10/bleed-decision-by-book-type, 10/set-trim-then-margins

### `print-safe-margins` (blocker, automatic)
Text and non-bleed art stay inside the safety margin.
- Pass: at least 0.5 in from trim (safety margin) with the inside margin by page count 0.375 to 0.875 in; outside, top, bottom at least 0.25 in (0.375 with bleed)
- Measure: PDF geometry (as checks pdf.text_geometry)
- Fix: pull the box inward
- Evidence: 10/interior-safety-margin, 10/inside-margin-by-page-count, 10/outside-top-bottom-minimum, 10/bind-edge-white-strip

### `print-min-type-embedded` (blocker, automatic)
Type is at least 7 pt and every font is embedded.
- Pass: every span at least 7 pt (including text in images and on the cover); all fonts embedded without subset traps
- Measure: file metadata
- Fix: embed the fonts and raise small text
- Evidence: 10/min-7pt, 10/embed-fonts-no-subset-trap, 10/pdf-standard-and-settings

### `print-image-dpi` (blocker, automatic)
Images are at least 300 dpi at placed size (600 for 1-bit).
- Pass: 300 dpi or more; 600 for line art; Book Studio gate rejects 139 dpi
- Measure: file metadata (as checks pdf.image_bounds and the dpi gate)
- Fix: regenerate or upscale line art first
- Evidence: 10/kdp-min-300-dpi, 10/is-bw-image-rules, 10/upscale-line-art-first

### `print-single-pages` (blocker, automatic)
The interior is single pages, not spreads.
- Pass: every page is one trim-size page; spreads are two facing pages
- Measure: file metadata
- Fix: split spreads into single pages
- Evidence: 10/single-pages-only

### `print-page-count-and-blanks` (high, automatic)
Page count is valid and blank runs are within limits.
- Pass: at least 24 pages (hardcover 75), even count, multiple of 4 or 8; at most 4 blank pages in a row at the start or middle and 10 at the end
- Measure: file metadata (as checks pdf.blank_pages)
- Fix: pad or trim the signature
- Evidence: 10/page-count-min-and-even, 10/blank-page-limit, 10/signature-by-trim

### Other applicable checks
- `workbook-one-sentence-instruction` (medium) — Child-facing instructions are one imperative sentence; adult text sits apart.
- `workbook-one-drawing-hand` (medium) — All art in the set is in one drawing hand.
- `workbook-answer-key-mirror` (medium) — The answer key mirrors the exercises in order, headings and page numbers.
- `workbook-ghost-example` (low) — A new exercise type opens with item 1 done in grey.
- `workbook-answer-space-size` (medium) — Answer spaces are sized to the hand.
- `workbook-unit-module` (medium) — Units are modules in a fixed order with a review every 3rd or 4th unit.
- `workbook-topic-opener-left` (low) — Topic openers fall on a left page.
- `workbook-colour-no-neighbour-repeat` (low) — No accent hue repeats on consecutive items or facing pages.
- `print-colour-ink` (medium) — Colour files obey the ink limits where the printer states them.
- `print-spine-text-page-count` (medium) — Spine text only at 80 pages or more.
- `print-locator-folios` (low) — Folios and locators match the page parity rule.
