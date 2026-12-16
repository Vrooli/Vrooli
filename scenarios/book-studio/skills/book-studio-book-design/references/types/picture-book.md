# Picture book (art-led, ages 2 to 8)

Type id: `picture-book` · audience: read-aloud, ages 3 to 6 (2 to 8) · reading level: `picture-book` · source: `templates/picture-book.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get picture-book --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `FB` | full-bleed painting, text in the quiet zone | 6-9 of 12 as home family | One painting across both pages; text directly on the art, no band or box, in the emptiest region. |
| `HP` | art page + paper text page | 6-9 of 12 as home family | One square page bleeds on three edges, facing page is paper with one block (45-65 % of page width). |
| `WS` | white ground, spot art | 6-9 of 12 as home family | Unframed spot art with feathered edge, ink 25-60 % of spread, white carries the type. |
| `FF` | full spread with brush circle | event or home | Art across both pages, text in a hand-brushed white circle about 62 % of page width on the right page. |
| `SB` | split colour page + bubble | event | One flat colour page with an oval close-up (about 85 % of page height) plus one wide establishing page. |
| `DV` | disc vignette | event | White pages with discs 75-90 % of page height alternate with full-bleed spreads. |
| `EV-wide` | wide full-bleed for scale | 2-4 event spreads per book | A wide spread for scale or place; the biggest scale change lands on the turn. |
| `EV-close` | close-up in bubble or disc for feeling | 2-4 event spreads per book | A close-up carries the emotion. |
| `EV-gutter` | gutter-crossing picture | 1 near the climb (1-6 per book across the corpus) | A figure or a path crosses the fold; faces never sit in it. |
| `WL` | wordless spread | 1 of 12 (up to 3) | No text frame; follows the heaviest text spread. |
| `PP` | panel page used once | at most 1 per book | A 2 x 2 comic grid for a list, then broken. |
| `CL` | closing single page | 1 | One page, one spot, no text. |

### Sequence rules
- **home-family** — Pick one home family and spend 2 to 4 spreads on event types; pure-family books work when camera and scale change every spread.
- **class-run** — Never run the same spread class more than 3 times in a row.
- **text-side** — Alternate the text side every 1 to 2 spreads; never the same side three times in a row.
- **camera** — Change camera distance on every turn, or at least every second spread; reveal the biggest scale change on the turn.
- **text-after-art** — Follow a text-heavy spread with a text-light or wordless one.
- **calm-loud** — Alternate calm and loud spreads; repeat a frame then break it once at the end.
- **turn** — Design every turn: hook at the foot of the left page, payoff on the next spread; rhyme lands after the turn.
- **motion** — Subject motion runs left to right, the direction of the turn.
- **bookend** — Open and close on the same composition or object.
- **mid-pivot** — Mark the turning point with one grid change.
- **one-reveal** — One idea and one reveal per spread.
- **pan** — Consecutive full-bleed spreads can pan with a shared horizon.

### Randomise within invariants
- **home family** (`page_types.home`) — choices ["FB","HP","WS","FF","SB","DV"]; one per book; 6-9 of 12 spreads
- **event spreads** (`page_types.event_count`) — range [2,4]
- **first text side** (`grid and text placement.text_side_start`) — choices ["left","right"]; alternation rule still holds
- **body size** (`type chassis.body_size_pt`) — range [14,30]; quiet zone still fits at this size
- **leading** (`type chassis.leading_ratio`) — range [1.35,1.45]
- **alignment** (`type chassis.alignment`) — choices ["left","centred"]; centred only for 2-6 lines on its own page
- **block width on art** (`grid and text placement.block_width_pct_of_spread_on_art`) — range [20,35]
- **words per spread mean** (`words.words_per_spread_age_2_5.mean`) — range [10,30]; age band decides: board 3-5, read-aloud 35-60
- **wordless spreads** (`words.wordless_spreads`) — range [1,3]
- **gutter-crossing spreads** (`page_types.EV-gutter`) — range [1,6]; faces never in the fold
- **emotion-to-ground table** (`colour roles.emotion_to_ground`) — choices ["author a table per book"]
- **cover title treatment** (`furniture and devices.cover_title`) — choices ["key word large","title on a path","title as speech","title in the sky"]
- Invariant **no-box** — text is never set in a band or box under a small picture
- Invariant **no-face** — text never covers a face or busy detail
- Invariant **gutter** — no faces or key words in the gutter band
- Invariant **class-run-3** — no spread class more than 3 times in a row
- Invariant **ragged** — text is never justified
- Invariant **bleed** — any bleed page means the whole file has bleed

## Design parameters

### trim, bleed, safe area
- **page_shape**: square (estimate) — Book Dash pages about 200 mm square (estimate from pixels); landscape also seen
- **trim_in**: 8.5 x 8.5 (estimate) — KDP regular trims have no square; both are on the large-trim table
- **spread_ratio**: 2:1
- **bleed_in**: 0.125
- **bleed_whole_file**: true — full-bleed spreads force bleed on the whole interior file
- **interior_safety_in**: 0.5
- **gutter_keepout_pct_of_spread_width**: 8 (estimate) — no faces or key words in the centre band; derived from one photographed hardcover
- **text_from_trim_pct_of_spread_width**: 8 (estimate)
- **text_from_gutter_pct_of_spread_width**: 15 (estimate)
- **single_pages_in_file**: true — design the 2:1 spread, export two facing single pages

### pagination
- **printed_pages**: 32 — multiples of 8; nonfiction picture book to 96
- **story_spreads**: 12 — self-ended 32 = 24 story pages
- **image_set**: 14 = cover + 12 spreads + closing page
- **manuscript_segments**: 27 — cut the text into 26 to 28 strips, not 32
- **beginning_middle_end_split**: [0.25,0.5,0.25] — quarter / half / quarter; 7/14/7 on a 28-page story, about 3/6/3 of 12 spreads (derived); rule of thumb from one teacher, not a gate
- **min_pages_kdp_softcover**: 24 — KDP hardcover needs 75 pages, so the 32-page picture book is softcover on KDP
- **spread_or_single_per_story_page**: chosen per beat

### grid and text placement
- **text_zone**: chosen after the picture, in the quiet zone the art leaves
- **quiet_zone_size_pct**: {"width_of_page":[35,45],"height_of_page":[10,25]} — asked of the art step, per text block
- **quiet_zone_min_pct_of_spread**: 28 (estimate) — plain wash, Ann-Nem-Oh-Nee
- **blocks_per_spread_max**: 3 — 4 only for a staggered conversation
- **lines_per_block**: [2,6] — on art; 1 to 3 lines when several blocks
- **block_width_pct_of_spread_on_art**: [20,35]
- **block_width_pct_of_page_on_paper_page**: [45,65]
- **text_share_pct_of_spread_area**: [2,6]
- **anchor_mode**: free per spread on art; fixed on a paper-page template
- **gaze_offset_pct_of_spread_width**: [5,12] — from the focal figure, in the whitespace it looks into
- **speaker_offset_pct_of_spread_width**: 15 — maximum, from the mouth, at speaker height
- **text_on_faces_or_detail**: never
- **text_container**: none (no box, band or tint); a flat wash or painted strip only where the art has no quiet zone
- **wash_opacity**: 0.6 (estimate) — dominant colour at 60 % opacity (one book)
- **text_page_ground**: #F3F3F1 with grain — off-white paper or the art paper cream; never tinted to the art; one book measured
- **text_page_vertical_anchor**: follows the art focal point; fixed 34-66 % when the template fixes it

### type chassis
- **body_face_class**: light geometric or rounded sans (19 of 25 Book Dash); old-style serif the alternative (5 of 25)
- **faces_per_book**: 1 — second face for one named role only: sound words, a second voice, the cover title
- **body_size_pt**: 22 (estimate) — judge by the white around it; trade teachers say 14-18
- **leading_ratio**: 1.32 — open to 1.6 for centred blocks of 2-4 lines
- **measure_chars**: 26 — display block, not running text
- **alignment**: flush left ragged right on or beside art; centred for 2-6 lines on its own page
- **justify**: never
- **hyphenation**: off in blocks
- **line_breaks**: by beat, clause or rhyme; never by box width
- **refrain**: one beat per line, fixed position, verbatim
- **couplet_per_block**: true
- **type_colour**: #222 or near-black on light ground; light on dark ground; size, weight and leading hold when colour flips
- **emphasis_per_block**: 1
- **loudness_ladder_x_body**: {"whisper":[0.2,0.4],"speech":1,"emphasis":[1.3,1.6],"call":[2,2.5],"exclamation":[3,4]} (estimate)
- **sound_words**: {"max_per_book":3,"size_x_body":[2.5,3]} — or tiny tags at 1/6 of the main line (02/sound-words-small-and-tucked)
- **turn_text**: sentence, rhyme or question ends at the turn; ellipsis handshake when a sentence runs across it
- **min_type_pt_print**: 7 — imprint 5-7 pt (est) is below the KDP floor
- **quotes_and_ellipsis**: curly quotes; ellipsis character
- **caps_letterspacing_pct**: [5,12]

### words
- **words_per_spread_age_2_5**: {"mean":[10,30],"range":[5,30]}
- **words_per_book_12_spreads**: [85,370]
- **words_per_spread_read_aloud_4_8**: [35,60] — book 450-800
- **total_words_ceiling**: {"typical":500,"max":1000} — another teacher: 150-1000, trending to 300
- **word_curve**: heaviest spread at the meeting or setup; least text and largest art at the emotional peak; last spread lightest
- **wordless_spreads**: 1 — of 12; one after the heaviest text; 2-3 only in a wordless-peak book
- **text_heavy_threshold_words**: 40 (estimate) — a spread of about 40 words or more is followed by a text-light one
- **text_does_not_repeat_picture**: true

### colour roles
- **ground_per_beat**: change dominant ground hue at each beat, saturation mid
- **emotion_to_ground**: one table fixed per book; no universal table
- **speaker_colour**: one hue family per character, constant for the whole book
- **colour_budget**: optional: grey world, coloured hero on a halo keyed to emotion
- **paper_grain**: one grain layer over everything
- **cover_vs_interior_colour**: may differ deliberately

### furniture and devices
- **envelope**: cover; belongs-to page; endpaper spread; imprint + title spread; story; endpaper or closing page; back cover
- **endpapers**: pattern spread front and back, identical or with one change
- **belongs_to_line_pct_of_page_width**: [30,55]
- **imprint_type_pt**: [5,7] (estimate) — serif, justified italic allowed; KDP floor 7 pt applies on KDP files
- **exit_page_spot**: {"size_pct_of_page":[15,20],"from_bottom_pct":10} — one spot, no text; 15 % at about 10 % from the bottom edge in one book, 20 % in another
- **drop_initial**: once, to open the story, 2-3 lines
- **cover_title**: lettered into the art, key word large (about 3x) and function words small; never a band
- **cover_title_height_pct_of_cover**: [11,17] — per line; 11-14 typical, brush script about 17
- **cover_credits**: one baseline, about 5 % of cover height when set over art
- **cover_image_recurs_inside**: true
- **recurring_witness_character**: {"spreads":"most (9 of 12 Sbu, 10 of 13 Oyisa, 12 of 12 Sima and Siza)","size_pct_of_page_height":[8,12],"closing_page":"alone"}
- **stage_constancy**: fix the stage, vary the actors, on repeated wide spreads
- **balloons**: none by default; exception for crowds and classrooms
- **participation_space**: drawn into the picture, not a box

## Weak forms to reject
- Weak: One art box 261 pt wide (62 % of the page), 13-15 % of the page area, the same footprint on every page. Instead: footprint follows the beat: bleed, vignette, white spot, wordless; picture 65-85 % of page height or full bleed.
- Weak: Text always below the picture, centred, 12 pt, 1-4 lines, 38-80 % of the page empty. Instead: text in the quiet zone or on its own page, position per spread, size by voice.
- Weak: Line breaks by box width ("hair!" alone on a line); no turn awareness. Instead: break by beat; hook, turn and payoff.
- Weak: Sound word as plain caps in the caption; no voice by size or colour. Instead: sound lives in the art; loudness ladder.
- Weak: Cover is the first art box with a logo and level badge; licence pages 12-53 % of the book. Instead: title lettered into the art; designed envelope with one imprint spread and one exit spot.

## Critic checks (45 apply; 23 blocker/high)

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
- `home-family-share` (medium) — One home page family covers 6 to 9 of 12 spreads, with 2 to 4 event spreads.
- `wordless-spread-present` (medium) — There is a wordless spread, placed after the heaviest text.
- `word-curve` (medium) — Words per spread follow a curve: heaviest at setup, least at the emotional peak, lightest at the end.
- `page-turn-hook` (medium) — Page turns are designed: a hook at the foot of the left page, the payoff after the turn.
- `rhyme-lands-after-turn` (low) — A rhyme word lands after the turn, not before it.
- `type-size-picture-book` (medium) — Body size is one constant, large enough for the age.
- `one-face-one-size` (medium) — One body face and one body size per book.
- `leading-and-measure-picture-book` (low) — Leading and measure fit short blocks.
- `ragged-right-never-justified` (medium) — Text is ragged right and not justified in picture books.
- `colour-per-speaker-stays` (low) — A speaker keeps one colour for the whole book.
- `cover-title-in-art` (medium) — The cover title is lettered into the art, not a band over a picture.
- `envelope-present` (medium) — The book has a designed envelope: belongs-to page, endpapers, imprint spread, exit page.
- `print-colour-ink` (medium) — Colour files obey the ink limits where the printer states them.
- `print-spine-text-page-count` (medium) — Spine text only at 80 pages or more.
- `print-picture-book-32` (medium) — A 32-page picture book is a softcover on a KDP large trim.
- `print-locator-folios` (low) — Folios and locators match the page parity rule.
