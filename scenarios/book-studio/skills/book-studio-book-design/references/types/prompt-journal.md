# Open-prompt journal and activity book (page as object)

Type id: `prompt-journal` · audience: teen and adult makers; creative prompt books · reading level: `workbook` · source: `templates/prompt-journal.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get prompt-journal --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `prompt` | prompt page | most pages | Prompt block top outer edge, 85-90 % open. |
| `trick` | physical page | 1 in 5 to 1 in 20 | Fold-out, flap, pocket, stencil. |
| `refusal` | refusal or dedication page | occasional | Meta prompt. |

### Sequence rules
- **mix** — Prompt kinds interleaved at random.

### Randomise within invariants
- **prompt treatment** (`prompt and page.prompt_treatments`) — choices ["bold caps verb","white pill","outlined cloud","speech bubble","last word blank"]
- **trick interval** (`prompt and page.physical_trick_frequency.one_in_pages`) — range [5,20]
- **prompt kinds in rotation** (`prompt and page.prompt_type_mix`) — range [5,7]
- Invariant **no-grouping** — devices are never grouped

## Design parameters

### trim and print
- **page_count**: 230
- **trim**: digest size, flexible paperback spine (estimate)
- **paper**: plain white uncoated so markers and gel pens show through
- **ruled_page_recipe**: {"lines":25,"weight_pt":1,"grey":true,"more_space_at_top":true}
- **bleed_for_ruled_pages**: lines edge to edge with bleed; bordered block without
- **print_cues_for_maker_effort**: printed dotted guides for fold or cut

### prompt and page
- **prompt_block**: {"parts":["verb","object","1-3 line instruction"],"position":"top outer edge","reader_art_share_pct":[85,90]}
- **prompt_treatments**: ["bold caps verb ~12 pt with small-caps object","white pill over art","outlined cloud lettering","speech-bubble box","title with last word left blank"]
- **prompt_type_mix**: ["subject","constraint","material","concept","collection","meta","physical trick"] — about seven kinds interleaved at random, not grouped
- **printed_layer_and_reader_layer**: true
- **ground**: printed grey photo ground or one-colour ground; reader marks on top
- **physical_trick_frequency**: {"one_in_pages":[5,20]} (estimate)
- **refusal_and_permission**: a page that refuses or dedicates
- **one_rule_whole_book**: true
- **start_date_page**: true
- **cut_cross_reference**: true
- **sticker_and_collage_pages**: true
- **cut_pages_back_to_back**: cut pages printed back to back

### devices
- **page_is_the_tool**: true
- **device_density**: {"every_n_pages":[5,20]} — mixed with plain pages, never grouped
- **paper_for_device**: check stock before specifying a flap or perforation
- **print_route**: perforation and die-cut routes unconfirmed — 07 open question

## Weak forms to reject
- Weak: Ruled lines and a sentence. Instead: a prompt block of three parts and a page designed as an object.

## Critic checks (22 apply; 15 blocker/high)

### `workbook-inline-figure-only` (high, derived threshold, automatic)
Workbook and nonfiction pages are not an inline figure with a caption below.
- Pass: under 40 % of figures are inline or half with a caption below; the rest are scene, spot-on-colour, labelled-drawing or full-art placements
- Measure: source data (figure placement and caption position per section)
- Fix: add page types and placements from the template; stop defaulting to `inline`
- Evidence: 07/machine-layout-failure-modes, 08/picture-first-text-second, 06/art-share-by-page-type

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
- `workbook-one-drawing-hand` (medium) — All art in the set is in one drawing hand.
- `workbook-answer-space-size` (medium) — Answer spaces are sized to the hand.
- `workbook-physical-device-spacing` (low) — Physical devices come every 5 to 20 pages and are mixed with plain pages.
- `journal-prompt-block` (medium) — A prompt has verb, object and one to three lines at the top outer edge, leaving 85 to 90 % open.
- `print-colour-ink` (medium) — Colour files obey the ink limits where the printer states them.
- `print-spine-text-page-count` (medium) — Spine text only at 80 pages or more.
- `print-locator-folios` (low) — Folios and locators match the page parity rule.
