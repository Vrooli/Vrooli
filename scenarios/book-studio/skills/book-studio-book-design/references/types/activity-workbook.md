# Activity workbook with a cast (ages 3 to 12)

Type id: `activity-workbook` · audience: pre-teen children, ages 3 to 12; cast-driven · reading level: `workbook` · source: `templates/activity-workbook.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get activity-workbook --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `colouring` | colouring page | 3 of every 5 in a colouring-led book | Art 85-95 % inside a border. |
| `activity` | activity page | 2 of every 5 | Instruction block, prop answer space, mascot at the point of use. |
| `scene` | scene or lesson page on a colour field | unit openers and lesson pages | Art 70-85 %, two text plates of about 8 %. |
| `puzzle` | puzzle page | every 3-5 pages | Maze, word search, match, crossword, dot-to-dot. |
| `review` | review page | after every 3rd-4th unit | Built from earlier content. |
| `trick` | physical page (fold, cut, sticker) | 1 in 5 to 1 in 20 | Printed dotted guides keep it doable. |
| `reward` | closing reward object | 1 per book | Certificate, pledge, keepsake. |

### Sequence rules
- **no-neighbour** — Never the same response type on consecutive pages; never the same accent colour on neighbours.
- **fixed-order** — A unit is a module in a fixed order; the reader learns where things are.
- **scaffold** — Three-state scaffold for story problems: answer filled, second addend filled, blank.
- **read-do** — Read a fact page, then do a page that uses it.
- **colour-then-line** — Colour pages before line-drawn pages where the book teaches drawing.

### Randomise within invariants
- **cast size** (`devices.cast_size.default`) — range [1,3]
- **accent hues** (`colour roles.accent_cycle.length`) — range [5,5]; hues drawn from the book palette
- **response types** (`pagination and sequence.response_types_per_book.typical_24_page_book`) — range [12,15]
- **puzzle cadence** (`pagination and sequence.puzzle_cadence`) — range [3,5]; pages between puzzles
- **review interval** (`pagination and sequence.review_cycle`) — range [3,4]
- **instruction size** (`type chassis.instruction.pt`) — range [8,10]; never below 7 pt
- **art share exercise page** (`art and text placement.art_share_pct_by_page_type.exercise_page_floor`) — range [30,45]
- **mascot lead size** (`devices.mascot_sizes.lead_pct_of_page_height`) — range [12,20]
- **physical trick interval** (`pagination and sequence.physical_trick_frequency.one_in_pages`) — range [5,20]
- **answer prop** (`art and text placement.answer_space_is_a_prop`) — choices ["scroll","treasure chest","picture frame","magnifying glass","oval cut into colour","window in a wall"]
- **reward object** (`devices.reward_object`) — choices ["certificate","pledge","keepsake shirt","sticker poster","cut-out game"]
- Invariant **no-bare-box** — no blank is a bare white rectangle
- Invariant **one-sentence** — child-facing instruction is one sentence
- Invariant **floor-25** — no page under 25 % full
- Invariant **key-mirror** — answer key mirrors exercise order and headings

## Design parameters

### trim, margins and print
- **trim_in**: 8.5 x 11 (estimate) — letter is the dominant KDP activity trim; check the printer table
- **bleed_trigger**: any image page that touches the edge triggers bleed for the whole file
- **scale_art_to_bleed**: true
- **inside_margin_in_by_pages**: {"24-150":0.375,"151-300":0.5,"301-500":0.625,"501-700":0.75,"701-828":0.875}
- **outside_top_bottom_in**: {"no_bleed_min":0.25,"with_bleed_min":0.375,"measured_from_bleed_edge":0.5}
- **min_type_pt**: 7
- **ink_mode**: colour or one ink; one-ink interiors keep the same structure

### pagination and sequence
- **frame_is_the_family**: true
- **unit_module**: same blocks in the same order every unit
- **review_cycle**: a review after every 3rd or 4th unit, built from earlier content
- **topic_opener_page**: left (verso) page
- **response_types_per_book**: {"min":6,"typical_24_page_book":[12,15],"never_same_on_consecutive_pages":true}
- **puzzle_cadence**: one puzzle every 3 to 5 pages
- **colouring_to_activity_ratio**: 3 colouring pages to 2 activity pages
- **read_do_alternation**: read page then do page on every spread (ranger books)
- **drill_then_puzzle**: true
- **min_page_fill_pct**: 25 — no page under 25 % full unless a deliberate section break
- **physical_trick_frequency**: {"one_in_pages":[5,20],"working_figure_per_pages":10} (estimate) — devices mixed with plain pages, never grouped

### art and text placement
- **art_share_pct_by_page_type**: {"colouring":[85,95],"lesson_or_activity_on_colour_field":[70,85],"scene_page":70,"exercise_page_floor":30,"colour_spread":[45,60],"puzzle_page_min":20,"text_only_weak_form":"<5"} (estimate) — estimates from sheet reading; 30 % is the floor that reads as loved
- **text_on_plates**: never on raw paint; opaque plates of about 8 % of the page each
- **text_block_max_pct_of_page**: 40
- **scene_pages_break_the_grid**: true
- **vignette_edge_not_box**: true
- **picture_flexes_to_caption**: true
- **answer_space_is_a_prop**: {"prop_share_of_page_pct":[40,60],"bare_draw_here_box":"never"}
- **ghost_worked_example**: {"item_1_done_in_grey_pct":15,"pencil_glyph":true}
- **write_line_spacing_mm**: [12,14] — writing lines; table rows 9-10 mm; drawing boxes 60 x 55 to 110 x 80 mm (see 06/sized-to-the-hand)
- **drawing_box_mm**: {"min":"60 x 55","max":"110 x 80"}
- **numbered_dot_on_the_drawing**: true

### type chassis
- **instruction**: {"sentences":1,"pt":[8,10],"width_pct_of_page":[40,55],"voice":"imperative"}
- **instruction_for_readers_ceiling**: 3-4 lines at 8-8.5 pt
- **near_zero_writing_for_pre_writers**: true
- **face**: one friendly sans for body (Andika class); one display or hand-lettered face for titles
- **adult_text_separate**: true
- **title_type**: per-page title treatment from the title-type table

### colour roles
- **colour_encodes_meaning**: true
- **accent_cycle**: {"length":5,"neighbour_repeat":"never"}
- **difficulty_system**: 3 icons and 3 colours, printed in the legend, contents and every title band
- **fixed_role_box_colours**: true
- **hazard_colour**: one accent used only for hazard
- **border_encodes_section**: true
- **colour_saved_for_cover_and_finale**: optional

### devices
- **cast_size**: {"default":[1,3],"with_jobs":true,"large_cast_only_when_units_own_one":true,"max_observed":26}
- **mascot_sizes**: {"lead_pct_of_page_height":[12,20],"spot_pct_of_page_height":6,"spot_mm_in_margin":[12,25]}
- **mascot_at_point_of_use**: true
- **mascot_edge_guide**: mascot looks at or leans on the answer space
- **one_drawing_hand**: true
- **reward_object**: the book closes on an object the child finishes: certificate, pledge, keepsake, sticker poster
- **sticker_sheet**: {"characters_pct_of_page_height":[12,18],"placement":"inside covers or a separate sheet"} — die-cut tolerances and print route not in the sources (07 open question)
- **progress_inside_the_page**: true
- **hidden_jokes**: true

### furniture
- **section_header**: numbered header or activity band; title and instruction block
- **tab_names_unit**: true
- **folio**: per the folio conventions; running footer pair
- **name_date_line**: true
- **front_matter**: how-to-use page with the legend; contents by exercise; first task on the front matter page
- **back_matter**: answer key mirrors the exercise order; reward object; pays off
- **cover**: shows what is inside: the three page types; wordmark is a made thing

## Weak forms to reject
- Weak: A bare white rectangle labelled "Draw here". Instead: answer space as a prop that takes 40-60 % of the page.
- Weak: No cast, no colour system, no reward; art under 5 % of the page. Instead: cast with jobs, system that encodes meaning, art at least 30 % of every exercise page, a closing object.
- Weak: Same page frame with the same response type repeated. Instead: at least 6 response types, never neighbours.
- Weak: Pages under 25 % full after flow. Instead: no page under 25 % full.
- Weak: Mixed clip-art styles on one sheet. Instead: one drawing hand per book.

## Critic checks (34 apply; 20 blocker/high)

### `small-picture-text-band` (blocker, automatic)
No page is a small picture box with a text band under it.
- Pass: fail when, on a non-vignette page, image height is under 40 % of page height AND a centred text block sits below it; the book fails when 3 or more pages fail (the weak form is any 3 of the 8 weak-form-check-list tests)
- Measure: PDF geometry (image and text boxes per page, as in checks/pdf_image_bounds.py)
- Fix: choose a page type from the template (full bleed with quiet zone, art page plus paper page, white spot) instead of the inline-figure-plus-caption chassis
- Evidence: 01/weak-form-check-list, 01/what-the-weak-form-does, 02/weak-one-box, 02/weak-text-under, 03/fake-page-failure-checklist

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

### `workbook-cast-on-openers` (high, mixed)
A named recurring character appears on every section opener, and as a spot elsewhere.
- Pass: on every section opener at 12 to 20 % of page height; spot at about 6 % at the foot of exercises; cast size 1 to 3 (more only when units own a character)
- Measure: vision model (detect repeated figure) plus source data (cast list and placements)
- Fix: add a cast with jobs to the template and place it at the point of use
- Evidence: 07/love-audit-checks, 07/mascot-has-a-job, 07/mascot-two-sizes, 07/cast-size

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
- `workbook-physical-payoff` (medium) — The book ends on a physical or collectible payoff.
- `workbook-one-sentence-instruction` (medium) — Child-facing instructions are one imperative sentence; adult text sits apart.
- `workbook-one-drawing-hand` (medium) — All art in the set is in one drawing hand.
- `workbook-answer-key-mirror` (medium) — The answer key mirrors the exercises in order, headings and page numbers.
- `workbook-mascot-at-point-of-use` (low) — The mascot sits at the point of use, posed for the instruction.
- `workbook-ghost-example` (low) — A new exercise type opens with item 1 done in grey.
- `workbook-answer-space-size` (medium) — Answer spaces are sized to the hand.
- `workbook-unit-module` (medium) — Units are modules in a fixed order with a review every 3rd or 4th unit.
- `workbook-topic-opener-left` (low) — Topic openers fall on a left page.
- `workbook-colour-no-neighbour-repeat` (low) — No accent hue repeats on consecutive items or facing pages.
- `workbook-physical-device-spacing` (low) — Physical devices come every 5 to 20 pages and are mixed with plain pages.
- `print-colour-ink` (medium) — Colour files obey the ink limits where the printer states them.
- `print-spine-text-page-count` (medium) — Spine text only at 80 pages or more.
- `print-locator-folios` (low) — Folios and locators match the page parity rule.
