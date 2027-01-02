# Comic and graphic novel (western print)

Type id: `comic-graphic-novel` · audience: teen and adult; children comics via the same frame with fewer panels · reading level: `none (no comic level today)` · source: `templates/comic-graphic-novel.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get comic-graphic-novel --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `three-tier` | default page | most pages | Three tiers of 1-4 panels, one anchor panel. |
| `splash` | one full-page or full-bleed image | one per 12-15 pages (action 8-10) | Single panel page; text in the art. |
| `spread` | double-page spread | rare, designed | Used for set pieces; fold-safe. |
| `wordless-run` | silent sequence | 8-15 pages at a time | No balloons, panel size and rhythm carry the beat. |
| `black-ground` | text on black | once per 20-30 pages | Text without balloon on a black ground. |
| `opener` | chapter opener | one per chapter | Splash, title in the art, or one to four colour pages. |
| `essay` | text page | rare | Prose in the book voice. |

### Sequence rules
- **splash-spacing** — Splash pages spaced at the budget; no two within the budget interval.
- **turn** — Setup on the left page, payoff after the turn; shrinking panels before a flip.
- **mirror** — A page and its facing page are designed together unless the book uses independent pages.
- **shots** — Mix shot sizes on every page; establishing first per scene.
- **talk-silence** — Alternate talk and silence.
- **intensity** — Text-bearing pages form an intensity curve.

### Randomise within invariants
- **layout lattice** (`grid and panels.default_layout`) — choices ["three-tier","lattice-nine-cell","unequal-columns","borderless-vignette-on-white"]; one family per book plus event pages
- **panels per page** (`grid and panels.panels_per_page.default`) — range [5,7]
- **gutter** (`grid and panels.gutter_pct_of_page_width.default`) — range [1.5,2.5]
- **frame weight** (`grid and panels.frame_pt.default`) — range [0.3,1]
- **splash interval** (`grid and panels.splash_budget`) — range [8,15]; pages between splashes
- **slant angle** (`grid and panels.slanted_gutters.angle_deg`) — range [8,20]
- **lettering size** (`lettering.body_size_pct_of_page_width`) — range [1.6,2]; print size never below 7 pt (10/min-7pt)
- **balloon fill** (`lettering.balloon_fill_and_outline`) — choices ["white no stroke","white thin black outline","tinted per speaker"]
- **shapes** (`grid and panels.panel_shape_vocabulary`) — choices ["four-sided only","four-sided + diagonals"]
- Invariant **no-face** — balloon bounding boxes never overlap a face bounding box
- Invariant **anchor** — one anchor panel per page
- Invariant **panel-cap** — no page above 9 panels
- Invariant **bleed-fold** — no bleed toward the fold
- Invariant **lettering-layer** — lettering stays a separate layer

## Design parameters

### trim, bleed, safe area
- **page_ratio**: 0.66 — US/6x9; tankobon and A4 0.69-0.71; Sunday 0.73
- **trim_in**: 6 x 9 — 6 x 9 is ratio 0.667, inside the 0.65-0.67 US band; all three are on the KDP table (10/1-quick-reference-tables)
- **bleed_in**: 0.125
- **bleed_rule**: all or nothing per page; a bleeding panel bleeds to the trim on its outside edges; never toward the fold
- **bleed_edge_budget**: {"edges_per_page":[1,2],"panels_max":3}
- **live_area_for_text**: inside the 0.5 in safety margin
- **fold_safe_art**: no key art or text across the bind edge outside a designed double spread

### pagination
- **art_share_of_page_pct**: [85,97]
- **printed_pages**: multiples of 4 (pod) or 8 (offset) — Book Studio layout.py already uses 4/8
- **speed_rule**: wordless runs of 8 to 15 pages allowed in an action book
- **text_on_black**: {"frequency":"once per 20-30 pages","type":"white, no balloon in the loudest beats; balloons stay white elsewhere"}

### grid and panels
- **default_layout**: three tiers of 1 to 4 panels — modal layout in the corpus
- **panels_per_page**: {"default":[5,7],"range":[4,9],"peak_pages":[1,3]} — hard cap 9 outside a teaching comic
- **gutter_pct_of_page_width**: {"default":2,"range":[1.5,2.5],"heavy_ink":[2.5,3.5]} — Persepolis 2.5-3.5
- **horizontal_gutter**: thicker than vertical
- **frame_pt**: {"default":0.5,"range":[0.3,1]}
- **anchor_panel**: {"per_page":1,"share_of_page_pct":[40,65]}
- **size_equals_importance**: true
- **splash_budget**: {"default":"one per 12 to 15 pages","action":"one per 8 to 10"}
- **slanted_gutters**: {"angle_deg":[8,20],"max_per_page":2}
- **break_budget**: {"breaks_per_20_pages":3,"every_break_tied_to_a_beat_tag":true,"figure_overlap_scott_pilgrim":"2-4 per 60 pages"}
- **borderless_montage_tier**: allowed, one per scene
- **double_spread**: only for designed set pieces

### text placement
- **balloons_first**: reserve the text zone before the art; balloons before panel sizes
- **never_over_face**: true
- **balloon_share_of_panel_pct**: a number the template carries per tradition; start at Blame 15 % max, Gen 25-45 % (estimate)
- **reading_order**: Z path per tier, left to right; staircase of balloons top-left to bottom-right
- **balloon_in_top_third**: true
- **no_wall_between_speakers**: true
- **balloon_bridges_gutter**: allowed to carry order across a gutter
- **caption**: strip hung from the panel edge, or narration in open art, one of four caption types
- **caption_before_dialogue**: true
- **text_on_black_ground**: once per 20 to 30 pages (estimate)

### lettering
- **balloon_fill_and_outline**: {"fill":"white (88.6 % of 1,866 balloons)","no_stroke_pct":98.9} — Pepper&Carrot; webcomic, print black outline is the traditional alternative
- **body_size_pct_of_page_width**: 1.83 — 45.33 px on 2480; 10.9 pt on A4
- **print_body_pt**: [7,8] — on a 5.5-7 in trim, or 0.8-1.3 % of page height
- **size_tiers_x_body**: {"whisper":"<0.85","body":[0.85,1.15],"emphasis":[1.15,1.5],"shout":[1.5,2],"peak":">=2"} — 79 % of text is body tier
- **face**: one hand-lettering face for dialogue, one size
- **case**: all caps for dialogue in US tradition; mixed case for lowercase-narration styles
- **emphasis**: bold italic in caps; one stress word per balloon
- **balloon_padding_em**: 1 — above and below; centred text 97 %
- **balloon_size_by_lines**: {"1-4 lines":"width 12.7-21.2 % of page"}
- **tail**: {"aims_at":"mouth","ends_at_pct_of_way":[50,60],"width":"about one letter"}
- **text_per_page**: {"median_words":32,"median_balloons":6,"pages_without_speech_pct":16} — webcomic benchmark
- **words_per_page_print**: [20,60] — with silence; per beat
- **words_per_balloon**: short; cut words before the balloon grows
- **sfx**: {"tiers":2,"per_page_max":4,"calm_book_max":2} — SFX are art, on a separate layer
- **layer**: lettering on a separate vector layer, after inks and before colour
- **typography_rules**: crossbar I; three-period ellipsis; double hyphen; ?! order; numbers spelled out
- **voice_registry**: voice tag to balloon class table, one per book

### colour roles
- **ground_per_beat**: ground colour set per beat; colour per scene
- **colour_character_constant**: true
- **ink_only_value_ratio**: mood is the black-to-white ratio per panel; neighbours contrast; at most one full-black panel with white lettering plus one gradient panel on a page (Alita)
- **screentone**: print-safe frequency; shadows are dots

### furniture
- **folio**: per the folio table; outside bottom, small
- **chapter_opener**: per the chapter-opener table: splash, title in the art, or bleed opener page type
- **front_matter**: in the book voice; title sequence as spreads
- **back_matter**: prose back matter, bonus story in a different system
- **margin_jokes**: optional doodles in the margins
- **text_pages_interleaved**: essay pages as designed object

## Weak forms to reject
- Weak: Flowing prose with an inline or half-width figure and a caption below. Instead: panel pages with an anchor panel and balloons inside the art.
- Weak: One image per page at 13-30 % of the area. Instead: art 85-97 % of the page.
- Weak: Text set in the body face as paragraphs under the picture. Instead: lettering layer with balloons, captions and SFX.
- Weak: Every page the same footprint. Instead: splash, bleed, wordless run, black-ground page budgeted by frequency.

## Critic checks (37 apply; 22 blocker/high)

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

### `text-on-face-or-detail` (blocker, automatic)
Text never covers a face or busy detail.
- Pass: overlap area is 0 for balloons, captions and text blocks over faces; no text over the busiest 20 % of the art
- Measure: OCR boxes plus a face detector
- Fix: move the block or regenerate the art with the zone reserved; re-letter after inks
- Evidence: 01/text-never-on-faces-or-detail, 02/text-never-on-the-pattern, 04/balloon-bbox-vs-face-check, 03/never-over-the-face

### `text-contrast-on-art` (high, derived threshold, automatic)
Text keeps contrast on its ground.
- Pass: at least 4.5:1 (WCAG AA, not a corpus value: the corpus gives no target, see its open question); type colour follows the ground and size and weight hold when it flips
- Measure: colour stats (contrast of text pixels against ground)
- Fix: flip text colour with the ground; add a flat wash at about 60 % opacity; replan the zone
- Evidence: 02/open-contrast-target, 02/flip-colour-keep-size, 01/text-colour-follows-the-ground, 02/black-or-near-black-default

### `text-placement-judgment` (high, vision-judgment)
The text looks placed: it follows the gaze, the speaker and the beat.
- Judgment: Does the eye reach the text after the focal figure and in the order of the story? Text must sit in negative space, near the speaker or the gaze direction, not over the subject, with line breaks that follow the beat. Fail on: text in the same band on every page, text across a face or pattern, one-word lines, a block that fights the focal figure.
- Measure: vision model with the spread image and the beat tag
- Fix: regenerate the text zone and block per spread; reserve the zone before the art
- Evidence: 01/zone-before-text, 02/place-by-gaze-and-speaker, 03/eye-line-test, 04/balloon-placement-is-not-a-fixed-corner

### `gutter-faces` (high, automatic)
No face or key word sits in the gutter band.
- Pass: zero overlap with the centre band (8 % of spread width for picture books, the fold area for comics)
- Measure: OCR boxes plus a face detector
- Fix: move the subject onto one page
- Evidence: 01/gutter-safe-zone, 02/gutter-keepout, 10/no-faces-in-the-fold

### `imprint-type-size-print` (high, automatic)
Imprint and credit type still meets the 7 pt print floor.
- Pass: at least 7 pt on every text span (the imprint is 5 to 7 pt in the corpus, so on KDP files the floor wins)
- Measure: file metadata
- Fix: raise to 7 pt
- Evidence: 10/min-7pt, 02/imprint-type-size, 01/imprint-spread, 10/credit-line-size-vs-7pt

### `comic-art-share` (blocker, automatic)
Art covers 85 to 97 % of the page.
- Pass: 85 to 97 % (manga 88 to 97 %); the fake page with a small image and caption is far below
- Measure: colour stats plus PDF geometry
- Fix: rebuild the page on the three-tier grid
- Evidence: 03/art-share-of-page, 05/manga-art-share, 03/fake-page-failure-checklist

### `comic-panels-per-page` (high, automatic)
Panels per page stay in budget.
- Pass: default 5 to 7, range 4 to 9, hard cap 9 outside a teaching comic; peak pages 1 to 3; tiers three (up to four)
- Measure: source data or colour stats (connected-component panel detection)
- Fix: merge panels or reduce beats
- Evidence: 03/panels-per-page-table, 03/overcrowding-check, 03/three-tier-default, 05/manga-tier-count

### `comic-anchor-panel` (high, derived threshold, automatic)
Each page has one anchor panel of 40 to 65 % of the page.
- Pass: largest panel 40 to 65 % on a non-splash page; exactly one dominant panel
- Measure: colour stats (panel detection)
- Fix: enlarge the anchor and shrink the rest
- Evidence: 03/one-anchor-panel-per-page, 03/size-equals-importance, 05/manga-anchor-panel

### `comic-bleed-rule` (high, automatic)
Bleed is all or nothing per page and never toward the fold.
- Pass: a bleeding panel bleeds on its outside edges only; at most 1 to 2 edges per page and up to 3 panels; none to the fold except a designed spread; text inside the live area
- Measure: PDF geometry
- Fix: pull panels in from the fold or extend the bleed
- Evidence: 03/bleed-all-or-nothing, 03/bleed-edge-budget, 03/fold-safe-art, 03/text-inside-live-area, 05/manga-never-bleed-into-fold

### `comic-balloon-over-face` (blocker, automatic)
No balloon overlaps a face.
- Pass: overlap 0
- Measure: OCR boxes plus a face detector
- Fix: reposition the balloon; reserve the text zone first
- Evidence: 04/balloon-bbox-vs-face-check, 03/never-over-the-face, 03/balloons-before-panel-sizes

### `comic-balloon-order` (high, vision-judgment)
Balloons read in order (top-left to bottom-right, Z per tier; right to left for manga).
- Judgment: Trace one line through the balloons in the script order. Pass: the line moves forward without crossing back, speakers alternate in a staircase, and the first balloon is in the top third. Fail: balloons scattered in every corner, a tail pointing at the wrong head, or two close balloons whose speaker is unclear.
- Measure: OCR boxes plus vision model
- Fix: reorder or restage balloons
- Evidence: 04/balloon-order-reads-top-left-to-bottom-right, 04/no-wall-between-speakers, 03/eye-line-test, 03/z-path-per-tier, 05/manga-rtl-order

### `comic-lettering-size` (high, automatic)
Lettering is one face at one body size, scaled by a ladder, and never below the print floor.
- Pass: body about 1.83 % of page width (print 7 to 8 pt on a 5.5 to 7 in trim, 0.8 to 1.3 % of page height); tiers whisper <0.85, body 0.85 to 1.15 (79 % of text), emphasis 1.15 to 1.5, shout 1.5 to 2, peak 2 or more; one dialogue face; at least 7 pt
- Measure: file metadata plus OCR boxes
- Fix: set the lettering from the template
- Evidence: 04/pc-body-size-45, 04/pc-size-tiers, 04/print-balloon-type-7-to-8-pt, 04/one-face-one-size-for-dialogue, 10/min-7pt

### `comic-fake-page` (high, vision-judgment)
The page is not a re-layout with wrong hierarchy, odd gutter holes or overlapping rows.
- Judgment: Does the first panel read first, are gutters even with no white hole, are bottom-row panels aligned? Fail on: wrong hierarchy (a bottom-right panel enlarged so the eye lands there first), an odd white hole near the centre, bottom-row panels misaligned or overlapping, two balloons too close.
- Measure: vision model with the page image
- Fix: rebuild the layout from the template
- Evidence: 03/fake-page-failure-checklist, 03/page-hierarchy-levers, 03/eye-line-test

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
- `colour-by-beat` (medium) — Ground colour changes with the beat and is not held constant.
- `comic-gutter-and-frame` (medium) — Gutters and frames follow the table.
- `comic-splash-cadence` (medium) — Splash pages come at the budgeted interval.
- `comic-wordless-runs` (low) — An action book has wordless runs and talk alternates with silence.
- `comic-balloon-size-and-fill` (low) — Balloon fill, padding and size scale with the text.
- `comic-tail` (low) — Tails aim at the mouth and are one letter wide.
- `comic-lettering-layer` (medium) — Lettering is a separate vector layer, after inks and before colour.
- `comic-sfx-budget` (low) — Sound effects are few and treated as art.
- `comic-lettering-typography` (low) — Lettering typography rules hold.
- `comic-chapter-opener` (low) — Chapters open with an opener from the table, not a bold line.
- `comic-folio` (low) — Folios follow the comic table and are suppressed on splash and opener pages.
- `comic-black-ground-mode` (low) — Black-ground pages are rare and keep their text rules.
- `print-colour-ink` (medium) — Colour files obey the ink limits where the printer states them.
- `print-spine-text-page-count` (medium) — Spine text only at 80 pages or more.
- `print-locator-folios` (low) — Folios and locators match the page parity rule.
