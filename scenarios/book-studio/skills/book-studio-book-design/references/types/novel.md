# Adult novel (text only, with optional plates)

Type id: `novel` · audience: adult and young-adult fiction · reading level: `adult-trade` · source: `templates/novel.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get novel --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `text` | text page | most pages | Justified block, 29-38 lines. |
| `opener` | chapter opener | one per chapter | Recto, head sunk 12-25 %. |
| `scene-break` | scene break within a page | by scene | Blank line or spaced dots. |
| `half-title` | front-matter set | 1 | Half-title, title, copyright, dedication. |
| `plate` | plate on a recto, blank verso | optional | Illustrated novels only. |

### Sequence rules
- **recto-opener** — Chapters start on a recto; the verso before may be blank.
- **no-head-on-opener** — No running head on an opener page.
- **escalate** — Scene break, then section head, then chapter, in escalating signals.

### Randomise within invariants
- **trim** (`trim, margins and pagination.trim_in`) — choices ["5 x 8","5.25 x 8","5.5 x 8.5","6 x 9"]
- **body size** (`type chassis.body_size_pt`) — range [10.5,11]
- **leading** (`type chassis.leading_pt`) — range [13.5,14]
- **head sink** (`furniture.chapter_opener.head_sink_pct_of_page_height`) — range [12,25]
- **scene break form** (`furniture.scene_break`) — choices ["blank line","spaced dots"]
- **head numeral form** (`furniture.chapter_head_form`) — choices ["numeral","word","numeral + title"]
- **face** (`type chassis.body_face`) — choices ["old-style serif (Literata class)","transitional serif"]
- Invariant **recto-open** — chapters open on a recto
- Invariant **measure** — measure stays inside 45-75 characters
- Invariant **fonts-embedded** — fonts embedded

## Design parameters

### trim, margins and pagination
- **trim_in**: 5.5 x 8.5
- **bleed_in**: none (text only) — add 0.125 in only for bleeding plates
- **text_block_pct_of_page**: {"width":[77,84],"height":[80,85]} — margins 8-12 %
- **margin_split**: mirrored, inside larger by page-count band
- **lines_per_page**: [29,38]
- **words_per_page**: derived from size, leading and block
- **chapter_length_words**: 3159 — median, Standard Ebooks
- **page_count_signature**: multiple of 4 (pod) or 8 (offset)
- **min_pages_kdp**: 24

### type chassis
- **body_face**: old-style serif
- **body_size_pt**: 10.5 — KDP print band 10-12 (10/print-body-10-to-12)
- **leading_pt**: 13.5 — 125-130 % default; check band 120-145 %
- **measure_chars**: 55 — target 50-62; warn outside 45-75
- **align**: justified, hyphenated
- **indent**: 1 em; no paragraph space; indent xor space
- **first_paragraph**: flush left; small-caps run-in of the first words
- **drop_cap**: off by default (0 of 60 Standard Ebooks books) — drop cap CSS for KDP in 09/drop-cap-css-kdp if chosen
- **dialogue**: ragged, never forced to justify short lines
- **bottoms**: ragged bottoms allowed
- **widows_orphans**: minimum two lines
- **kerning_ligatures_figures**: kerning on; ligatures; old-style or lining figures per face
- **quotes_and_dashes**: curly quotes; American punctuation; em dash form; ellipsis glyph
- **emphasis**: italic; strong as small caps

### furniture
- **chapter_opener**: {"opens_on":"recto","head_sink_pct_of_page_height":[12,25],"running_head":"none","folio":"foot, centred"}
- **chapter_head_form**: numeral form and small-caps head per table
- **running_head**: title on verso, chapter on recto; folio at the outer corner
- **scene_break**: {"print":"blank line or spaced dots","ebook":"25 % hairline","signals":"three escalating"}
- **front_matter**: half-title, series list on verso, title page, copyright, dedication, epigraph
- **back_matter**: about the author, series list, other books
- **cover**: cover is type; title block per size table
- **divisions**: part and book divisions; prologue and epilogue
- **epistolary_and_inserts**: letters, play interludes, verse, block quotes via the insert tables
- **genre**: sources are silent on romance, sci-fi, thriller; use the neutral book skin
- **plates**: optional; a recto with blank verso (78 x 82 %) every 6-14 pages

## Weak forms to reject
- Weak: Bold chapter line, paragraph space, no indent, no front matter order. Instead: sunk head, em indent, front matter order.

## Critic checks (24 apply; 11 blocker/high)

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
- `novel-visual-richness` (medium) — Illustrated novels use plates on a recto with a blank verso, at the plate rate.
- `novel-trim-and-block` (medium) — Trim and text block fit a novel.
- `novel-paragraph-style` (medium) — Paragraphs are indented and justified; the first paragraph is flush.
- `novel-widows-orphans` (low) — No widows or orphans, and word spacing stays even.
- `novel-chapter-opener` (medium) — Chapters open on a recto with a sunk head and no running head.
- `novel-running-head-folio` (low) — Running heads and folios follow the recipe.
- `novel-scene-break` (low) — Scene breaks use the escalating signals.
- `novel-front-matter-order` (low) — Front matter follows the order.
- `novel-typography-marks` (low) — Quotes, dashes and ellipses are typographic.
- `novel-genre-skin` (low) — Genre books wear the neutral book skin (the corpus carries no genre conventions).
- `print-colour-ink` (medium) — Colour files obey the ink limits where the printer states them.
- `print-spine-text-page-count` (medium) — Spine text only at 80 pages or more.
- `print-locator-folios` (low) — Folios and locators match the page parity rule.
