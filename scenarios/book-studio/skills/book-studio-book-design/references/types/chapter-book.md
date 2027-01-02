# Illustrated chapter book and middle grade

Type id: `chapter-book` · audience: ages 6 to 12 · reading level: `middle-grade` · source: `templates/chapter-book.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get chapter-book --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `opener` | chapter opener with picture | one per chapter | Picture 18-28 % of page height, title in a notch, decorated initial. |
| `text` | text page | most pages | Prose with scene breaks. |
| `spot` | text page with spot art | every other page (6-9) or per chapter (9-12) | Spot of a fifth to a quarter of a page. |
| `plate` | plate on a recto, blank verso | every 6-14 pages (classic form) | 78 x 82 % of the page. |
| `tinted` | tinted-ground page | clusters by scene | Art as a wash behind text. |
| `double-spread` | full double-spread painting | one per 40-60 pages | A set piece. |

### Sequence rules
- **plate-rhythm** — Plates every 6 to 14 pages, on a recto.
- **no-long-bare-run** — No bare text run beyond 30 pages without art.
- **cluster** — Dark or tinted spreads cluster by scene.
- **set-piece** — Set-piece pictures between dense text.

### Randomise within invariants
- **illustration rate** (`art placement and rhythm.illustration_rate`) — choices ["every other page","one per chapter","plate every 6-14 pages"]; age band decides
- **plate interval** (`art placement and rhythm.plate.every_book_pages`) — range [6,14]
- **opener picture height** (`art placement and rhythm.chapter_opener_picture.share_of_page_height_pct`) — range [18,28]
- **spot size** (`art placement and rhythm.three_weights.marginal_vignettes`) — range [20,25]; percent of page
- **chapter head sink** (`furniture.chapter_head`) — range [12,25]; percent of page height
- **body size** (`type chassis.body_size_pt`) — range [11,14]
- **scene break form** (`furniture.scene_break`) — choices ["blank line","spaced dots"]
- Invariant **plate-verso** — a plate has a blank, unnumbered verso counted in the pagination
- Invariant **no-bare-30** — no art-free run over 30 pages

## Design parameters

### trim and pagination
- **trim_in**: 5.5 x 8.5 (estimate)
- **bleed_in**: 0.125 — only when a plate or opener bleeds
- **words_total**: [5000,15000] — first chapter book 3,000-5,000 per one source; middle grade 20,000-55,000 (see Where sources disagree)
- **pages**: [100,180]
- **chapter_length_words**: 3159 (estimate) — adult-novel median; scale down for 6-9
- **chapter_opens**: new page; recto for the classic form
- **signature_multiple**: multiple of 4 (pod) or 8 (offset)

### art placement and rhythm
- **illustration_rate**: {"ages_6_9":"about every other page, mostly spots","ages_9_12":"a handful, perhaps one per chapter"}
- **three_weights**: {"plates":"a left page or a whole spread","tinted_ground_pages":"art as a wash behind text","marginal_vignettes":"1/5 to 1/4 page, soft edge"}
- **spread_art_rates**: {"full_page_or_spread_painting":"about 1 in 3 (Half-Blood Prince)","some_art":"about 1 in 2","half_page":"about 1 in 8","all_text_on_cream":"about a third (Order of the Phoenix sample)"} (estimate)
- **dark_or_tinted_spreads**: cluster by scene, not at random
- **double_spread_painting**: one per 40-60 pages with half and quarter-page spots between
- **plate**: {"width_pct_of_page":78,"height_pct_of_page":82,"every_book_pages":[6,14],"verso":"blank, unnumbered, counted","caption":"quoted from the text, tracked small caps about 7 pt, 2 lines max"} (estimate)
- **art_share_pct_of_page**: {"chapter_opener":22,"plate_page":80,"text_runs_between":0} (estimate) — 0 % art on 30+ page runs
- **chapter_opener_picture**: {"share_of_page_height_pct":[18,28],"top_pct_of_page":35,"title_notch":"CHAPTER I in a white notch cut from the lower right"}
- **one_component_for_section_heads**: same opener component on contents, list of illustrations and dedication
- **text_block_pct_of_page**: {"width":[77,85],"height":[80,85],"picture_led_novella_width":65} — under 70 % wide needs a reason (art or a short block)
- **text_wrap_and_initials**: dropped initial wrap rules; text sandwich between plates
- **inline_objects**: letters, notes, signs as in-world objects
- **silhouette_strip**: along the foot of text pages as a running device
- **per_chapter_border_and_ground**: optional
- **figure_css**: figure placement rules for the plate and spot

### type chassis
- **body_face**: old-style serif, or a readable sans for ages 6-8 (Andika class)
- **body_size_pt**: {"ages_9_12":[11,12],"ages_6_8":[13,14]} (estimate) — adult default 10.5-11 pt; children larger
- **leading_ratio**: 1.4 — adult 125-130 %; Book Studio middle-grade today 1.4
- **measure_chars**: 52 — Book Studio middle-grade today 52
- **justify**: justified with hyphenation for ages 9-12; ragged right for 6-8 — see Where sources disagree
- **first_paragraph**: flush, small-caps run-in
- **indent**: 1 em, no paragraph space
- **drop_cap**: off by default
- **widows_orphans**: controlled

### furniture
- **chapter_head**: sunk 12 to 25 % of the page; no running head on the opener; folio at the foot
- **running_head**: title verso, chapter recto; folio at the outer corner
- **scene_break**: blank line or spaced dots in print
- **front_matter**: half-title, title, copyright, dedication, contents with list of illustrations
- **back_matter**: about the author, other books
- **cover**: type as cover art; title block per the size table

## Weak forms to reject
- Weak: Prose-only flow; inline figure with caption below. Instead: opener picture, spots, plates and tinted pages at stated rates.
- Weak: Chapter opener is a bold line like the body. Instead: chapter head sunk 12-25 % with a picture and one component for all section heads.

## Critic checks (27 apply; 15 blocker/high)

### `small-picture-text-band` (blocker, automatic)
No page is a small picture box with a text band under it.
- Pass: fail when, on a non-vignette page, image height is under 40 % of page height AND a centred text block sits below it; the book fails when 3 or more pages fail (the weak form is any 3 of the 8 weak-form-check-list tests)
- Measure: PDF geometry (image and text boxes per page, as in checks/pdf_image_bounds.py)
- Fix: choose a page type from the template (full bleed with quiet zone, art page plus paper page, white spot) instead of the inline-figure-plus-caption chassis
- Evidence: 01/weak-form-check-list, 01/what-the-weak-form-does, 02/weak-one-box, 02/weak-text-under, 03/fake-page-failure-checklist

### `art-height-on-plate-page` (high, automatic)
Where a plate-and-caption page is used the plate is large and flexes with the caption.
- Pass: plate 65 to 85 % of page height with a 15 to 20 % caption strip; 2 caption lines: 70 to 75 %; 4 to 5 lines: 55 to 60 %; 6 to 8 lines: 38 to 45 %
- Measure: PDF geometry
- Fix: flex art height inversely with caption length; below 65 % with a short caption is the weak form
- Evidence: 01/plate-and-caption-works-when-the-plate-is-big, 07/picture-flexes-to-caption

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

### `longform-illustration-rate` (blocker, derived threshold, automatic)
An illustrated chapter book carries art at the rate of its age band.
- Pass: ages 6 to 9: an illustration about every other page, mostly spots; ages 9 to 12: a handful, about one per chapter; plates every 6 to 14 pages in the classic form; no art-free run over 30 pages
- Measure: PDF geometry (images per page) plus source data
- Fix: schedule spots and plates from the template; add openers with a picture
- Evidence: 09/chapter-book-density, 09/plate-placement, 08/three-weights-of-illustration, 06/page-count-and-trim-of-an-open-book

### `longform-chapter-opener-picture` (high, automatic)
Each chapter opens with a picture and one opener component.
- Pass: picture 18 to 28 % of page height (or 22 to 35 % in the corpus ranges) with the title in a notch or below; the same component on contents, list of illustrations and dedication
- Measure: PDF geometry
- Fix: add the opener component with a picture to every chapter
- Evidence: 08/chapter-opener-picture-with-notch-title, 09/kidnapped-device-family, 09/chapter-opener-page

### `imprint-type-size-print` (high, automatic)
Imprint and credit type still meets the 7 pt print floor.
- Pass: at least 7 pt on every text span (the imprint is 5 to 7 pt in the corpus, so on KDP files the floor wins)
- Measure: file metadata
- Fix: raise to 7 pt
- Evidence: 10/min-7pt, 02/imprint-type-size, 01/imprint-spread, 10/credit-line-size-vs-7pt

### `novel-type-chassis` (high, automatic)
Body face, size, leading and measure sit in the band.
- Pass: old-style serif 10.5 to 11 pt on 13.5 to 14 pt (125 to 130 %, check band 120 to 145 %); 48 to 60 characters per line (target 50 to 62, warn outside 45 to 75); 29 to 38 lines per page; at least 7 pt
- Measure: file metadata plus OCR boxes
- Fix: set the chassis from the template
- Evidence: 09/body-size-print, 09/leading-ratio, 09/measure-chars, 09/lines-per-page, 10/min-7pt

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
- `longform-three-weights` (medium) — Pictures come in three weights: plates, tinted-ground pages and marginal vignettes.
- `novel-trim-and-block` (medium) — Trim and text block fit a novel.
- `novel-paragraph-style` (medium) — Paragraphs are indented and justified; the first paragraph is flush.
- `novel-widows-orphans` (low) — No widows or orphans, and word spacing stays even.
- `novel-chapter-opener` (medium) — Chapters open on a recto with a sunk head and no running head.
- `novel-running-head-folio` (low) — Running heads and folios follow the recipe.
- `novel-scene-break` (low) — Scene breaks use the escalating signals.
- `novel-front-matter-order` (low) — Front matter follows the order.
- `novel-typography-marks` (low) — Quotes, dashes and ellipses are typographic.
- `print-colour-ink` (medium) — Colour files obey the ink limits where the printer states them.
- `print-spine-text-page-count` (medium) — Spine text only at 80 pages or more.
- `print-locator-folios` (low) — Folios and locators match the page parity rule.
