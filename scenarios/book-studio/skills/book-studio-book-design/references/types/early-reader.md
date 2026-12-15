# Early reader (ages 4 to 9)

Type id: `early-reader` · audience: read-alone, ages 4 to 8 (5 to 9) · reading level: `early-reader` · source: `templates/early-reader.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get early-reader --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `S1` | one sentence, art half + text half | home form | A short sentence, large light type, the art half carries motion toward the gutter. |
| `BP` | balloon page | home form (balloon-led) | White page, figures lower, balloons upper. |
| `PP` | panel page | once | One 2 x 2 grid. |
| `WL` | wordless pause | at least one | Art only, after a text-heavy spread. |

### Sequence rules
- **side** — Alternate the art side; the page turn puts an art page next.
- **balloon-order** — Reading order inside the picture is height, then colour; balloons step up with character size.
- **repeat-break** — Repeat a frame then break it once.

### Randomise within invariants
- **first-reader size** (`type chassis.size_pt_on_200mm_square`) — range [30,40]
- **form** (`page_types.home`) — choices ["S1","BP"]
- **words per spread** (`pagination and words.words_per_spread_first_reader`) — range [4,10]
- **balloon tint per speaker** (`balloon-led staging.balloon_fill`) — choices ["author one tint per speaker"]
- Invariant **no-text-band** — no text band under a picture
- Invariant **left-aligned** — left aligned, never justified

## Design parameters

### pagination and words
- **printed_pages**: [32,64] — 32-64 or 32-60 by teacher
- **total_words**: [1000,2500] — other teacher: about 1500 maximum; balloon-led books run about 170-275 words
- **balloon_led_total_words**: [170,275]
- **words_per_spread_first_reader**: [4,10] — one short sentence per spread
- **words_per_page_balloon_led**: [2,12] — in one or two balloons
- **verse_words_per_spread**: 10 — never more than a rhymed couplet in one block

### type chassis
- **face**: single-storey "a" sans; light geometric
- **size_pt_on_200mm_square**: 40 (estimate) — Sbu; three to four times a typical Book Dash book; leading figures inconsistent (open question)
- **kdp_square_example_pt**: 30 — Comic Sans MS on an 8.5 in square canvas at 600 ppi
- **leading_ratio**: 1.15
- **block_width_pct_of_page**: 50 — centred vertically
- **alignment**: left
- **colour**: dark grey #555 (estimate)
- **pause_word_scale**: 1.3
- **balloon_serif_italic_stress**: one italic word per balloon; never bold

### balloon-led staging
- **ground**: pure white page
- **figures**: {"count":[1,3],"height_pct_of_page":{"large":60,"medium":30,"small":12}} (estimate)
- **balloons_in**: top quarter to upper half of the page; figures in the lower half grounded on one baseline
- **balloon_fill**: soft tint per speaker, no outline (or thin outline on white)
- **balloon_size_is_volume**: true
- **speaker_colour_constant**: true
- **panel_page**: once, then break
- **balloon_tangle**: once at most

### devices and furniture
- **level_badge**: series furniture, designed (not a stock red badge) — GDL badge called cheap but real series furniture
- **cover**: title lettered into the art
- **cast_per_book**: two figures with fixed voices

## Weak forms to reject
- Weak: One art box, one centred 12 pt line, ellipsis as the only turn device. Instead: one sentence per spread in large light type, or balloons staged on white.

## Critic checks (40 apply; 23 blocker/high)

### `small-picture-text-band` (blocker, automatic)
No page is a small picture box with a text band under it.
- Pass: fail when, on a non-vignette page, image height is under 40 % of page height AND a centred text block sits below it; the book fails when 3 or more pages fail (the weak form is any 3 of the 8 weak-form-check-list tests)
- Measure: PDF geometry (image and text boxes per page, as in checks/pdf_image_bounds.py)
- Fix: choose a page type from the template (full bleed with quiet zone, art page plus paper page, white spot) instead of the inline-figure-plus-caption chassis
- Evidence: 01/weak-form-check-list, 01/what-the-weak-form-does, 02/weak-one-box, 02/weak-text-under, 03/fake-page-failure-checklist

### `art-share-spread-floor` (blocker, derived threshold, automatic)
Picture-led spreads carry enough art: white-ground spot spreads at least 25 % ink, every other spread a full or near-full painting.
- Pass: every spread at 25 % or more; at least half the spreads at 85 % or more (home family FB or HP is 6 to 9 of 12); weak form is 13 to 30 % of a single page
- Measure: colour stats (non-white pixel share per spread) plus PDF geometry
- Fix: enlarge the art to the template page type; spot art feathered on white keeps 25 to 60 %
- Evidence: 01/default-twelve-spread-recipe, 01/white-ground-spot-pages, 01/what-the-weak-form-does, 01/book-form-families

### `art-height-on-plate-page` (high, automatic)
Where a plate-and-caption page is used the plate is large and flexes with the caption.
- Pass: plate 65 to 85 % of page height with a 15 to 20 % caption strip; 2 caption lines: 70 to 75 %; 4 to 5 lines: 55 to 60 %; 6 to 8 lines: 38 to 45 %
- Measure: PDF geometry
- Fix: flex art height inversely with caption length; below 65 % with a short caption is the weak form
- Evidence: 01/plate-and-caption-works-when-the-plate-is-big, 07/picture-flexes-to-caption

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

### `text-centred-under-picture` (high, automatic)
Text is not centred under the picture on every page.
- Pass: fewer than 3 consecutive spreads (and under 50 % of all) with a centred block under the art
- Measure: PDF geometry
- Fix: place the block in the quiet zone the art leaves, or on its own paper page with the template anchor
- Evidence: 01/weak-form-check-list, 02/weak-text-under, 01/text-zone-table

### `text-zone-quiet` (high, derived threshold, automatic)
Each text block sits in a quiet zone of the art.
- Pass: text bbox area has at most 40 % of the page median edge density; a quiet zone of 35 to 45 % of page width by 10 to 25 % of page height (or at least 28 % of the spread) exists where the block is
- Measure: colour stats (Sobel edge density and luminance variance under the text bbox)
- Fix: ask the art step for the quiet zone (image-tools book_art_recipe); or move the block; or paint a flat wash at about 60 % opacity
- Evidence: 01/zone-before-text, 02/zone-size-spec, 02/plan-the-zone-before-the-art, 02/zone-made-by-a-wash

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

### `spread-class-run` (high, automatic)
No spread class repeats more than 3 times in a row.
- Pass: run length of one class at most 3
- Measure: source data (page-type tags)
- Fix: insert an event spread
- Evidence: 01/spread-class-sequencing, 01/book-form-families

### `words-per-spread-band` (high, automatic)
Words per spread fit the age band.
- Pass: board 3 to 5 per spread and under 300 in the book; picture book mean 10 to 30 (5 to 30), 85 to 370 over 12 spreads, ceiling about 500 and 1000; read-aloud 35 to 60 per spread, 450 to 800 in the book; early reader 1000 to 2500, balloon-led 170 to 275
- Measure: OCR boxes
- Fix: cut words before shrinking the art or the type
- Evidence: 02/book-dash-words-per-spread, 02/board-book-word-budget, 02/read-aloud-long-form-bands, 02/age-band-table, 01/picture-book-total-word-counts

### `gutter-faces` (high, automatic)
No face or key word sits in the gutter band.
- Pass: zero overlap with the centre band (8 % of spread width for picture books, the fold area for comics)
- Measure: OCR boxes plus a face detector
- Fix: move the subject onto one page
- Evidence: 01/gutter-safe-zone, 02/gutter-keepout, 10/no-faces-in-the-fold

### `text-margins-from-trim` (high, derived threshold, automatic)
Text keeps its distance from the trim and the gutter.
- Pass: at least 8 % of spread width from trim (range 4 to 10) and 15 % from the gutter; and at least 0.5 in inside the KDP safety margin
- Measure: PDF geometry
- Fix: shift the block inward
- Evidence: 02/margins-from-trim-and-gutter, 10/interior-safety-margin

### `imprint-type-size-print` (high, automatic)
Imprint and credit type still meets the 7 pt print floor.
- Pass: at least 7 pt on every text span (the imprint is 5 to 7 pt in the corpus, so on KDP files the floor wins)
- Measure: file metadata
- Fix: raise to 7 pt
- Evidence: 10/min-7pt, 02/imprint-type-size, 01/imprint-spread, 10/credit-line-size-vs-7pt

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
- `text-position-varies` (medium) — The text block position moves with the picture, or follows a declared fixed anchor.
- `text-block-size-and-count` (medium) — Blocks per spread, lines per block and share of the spread follow the template.
- `line-break-single-word` (medium) — No line break leaves a single word alone, and breaks follow the beat.
- `text-ends-high-with-empty-paper` (medium) — Text does not end high on the page with empty paper below.
- `type-voice-ladder` (medium) — Size and weight carry voice: a loudness ladder exists and is used.
- `page-turn-hook` (medium) — Page turns are designed: a hook at the foot of the left page, the payoff after the turn.
- `one-face-one-size` (medium) — One body face and one body size per book.
- `leading-and-measure-picture-book` (low) — Leading and measure fit short blocks.
- `ragged-right-never-justified` (medium) — Text is ragged right and not justified in picture books.
- `colour-per-speaker-stays` (low) — A speaker keeps one colour for the whole book.
- `cover-title-in-art` (medium) — The cover title is lettered into the art, not a band over a picture.
- `early-reader-sentence-per-spread` (medium) — The first-reader form has one short sentence per spread in large type.
- `balloon-page-staging` (medium) — Balloon-led pages are staged: balloons in the upper half, figures grounded below, one tint per speaker.
- `print-colour-ink` (medium) — Colour files obey the ink limits where the printer states them.
- `print-spine-text-page-count` (medium) — Spine text only at 80 pages or more.
- `print-locator-folios` (low) — Folios and locators match the page parity rule.
