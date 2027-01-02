# Illustrated nonfiction (children reference, DK, Usborne, Eyewitness class)

Type id: `illustrated-nonfiction` · audience: ages 6 to 14 and general readers · reading level: `none (nearest: middle-grade)` · source: `templates/illustrated-nonfiction.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get illustrated-nonfiction --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `landmark` | full-spread opener | 1 per 5-8 spreads (children) or 10 articles (adult) | Claim in huge type plus a full-bleed ground and one silhouette. |
| `hero` | hero picture + text plate | most spreads | Picture 40-100 % of the spread. |
| `modular` | topic grid | common | 3 x 3 hero zone plus modules. |
| `map` | map spread | by topic | Everything orbits the map. |
| `timeline` | timeline band | by topic | Form by event count. |
| `activity` | activity spread | alternate with fact spreads | Paper tone and heading style change. |
| `reference-entry` | standard entry | in reference books | Fixed field set, detailed drawing. |

### Sequence rules
- **rhythm** — Alternate dense, sparse and hero spreads.
- **sibling** — Neighbouring spreads never repeat the same accent; the facing article tint never matches.
- **uniform-shape** — Spreads keep one shape so the reader learns the system in one spread.

### Randomise within invariants
- **hero share** (`art and text placement.hero_art_share_pct_of_spread`) — range [40,100]
- **landmark interval** (`pagination and spread budget.landmark_spread_rate`) — range [5,10]; spreads between landmarks
- **accent hues** (`colour roles.accent_cycle`) — choices ["author a five-hue cycle per book"]
- **callouts per spread** (`art and text placement.leader_lines.callouts_per_species_spread`) — range [8,12]
- **words per spread** (`art and text placement.words_per_spread_by_age`) — range [80,220]; age band decides
- **timeline form** (`art and text placement.timeline_form`) — choices ["straight line","vertical path","footer bar","year-by-year band"]
- **topic size** (`pagination and spread budget.topic_size_pages`) — choices [1,2,4]
- Invariant **text-40** — no text block over 40 % of the page
- Invariant **leader-hairline** — leader lines are hairlines no longer than a quarter of the spread
- Invariant **no-box-restyle** — box colour roles never change within a book

## Design parameters

### trim, grid and margins
- **trim_mm**: 195 x 233 — DK Big Ideas measured; Usborne scale about 250 x 300 mm is an estimate not in the lists; pick a KDP large trim (10/1-quick-reference-tables)
- **trim_in_for_kdp**: 8.5 x 11 (estimate)
- **columns**: {"count":3,"width_mm":55,"gutter_mm":4,"margin_mm":12}
- **modular_grid**: 3 x 3 topic grid with a hero zone plus equal modules; everything snaps to 1, 2 or 3 columns
- **bleed_in**: 0.125
- **store_ratios_not_pt**: true — until a measurement pass: title about 7.6 % of page height, body about 1.3 %

### pagination and spread budget
- **spread_is_the_unit**: one idea per spread
- **topic_size_pages**: {"small":1,"usual":2,"large":4,"big_ideas_range":[1,5]} — length follows content; box vocabulary and grid never change
- **left_page_opens_topic**: true
- **landmark_spread_rate**: {"children_reference_one_per_spreads":[5,8],"adult_reference_one_per_articles":10}
- **dense_sparse_hero_alternation**: true
- **activity_spreads**: alternate fact spreads with activity spreads that change paper tone and heading style
- **end_of_spread_payoff**: true
- **page_turn_is_the_reveal**: true

### art and text placement
- **hero_art_share_pct_of_spread**: [40,100]
- **text_plate**: one plate flush to an art edge; text fills the remainder
- **text_block_max_pct_of_page**: 40
- **text_never_on_raw_paint**: true
- **picture_sizes_vary_on_one_grid**: true
- **text_wraps_silhouette**: allowed on cutout heroes
- **picture_share_by_age**: rises as age falls: young about 80 % picture with a paragraph strip; older fewer, denser spreads
- **words_per_spread_by_age**: {"look_inside_style_3_5":[80,150],"snippets":[10,14],"balloon_comic_nonfiction":[80,220]} — picture share and words per spread are the two age parameters
- **leader_lines**: {"weight_pt":0.3,"max_length_pct_of_spread":25,"label_distance_mm":6,"callouts_per_species_spread":[8,12],"labels_per_cutaway":[5,15]}
- **label_size_pt**: [5,6.5] — below the KDP 7 pt floor; use 7 pt on KDP files (10/min-7pt)
- **callouts**: attached to the drawing, never stacked; numbered dots on the drawing
- **fact_field**: fixed place per entry
- **diagram**: built into the art; drawn as object; one per article states the thesis
- **process**: cards with numerals, not arrows
- **maps**: flat map for locating, illustrated map for discovering; locator inset and scale bar in the same corner
- **timeline_form**: by number of events: 8-16 straight line, 5 vertical path, one on a footer bar
- **flaps**: flap budget by age tier (about 80 on a Look Inside cover, over 90 on See Inside How Things Work)
- **atlas_country_spread**: 6 slots: title tag, 50-70 word intro, big map, 6-9 photographs as circles, legend panel, badge

### type chassis
- **body**: {"size_pt":8.5,"leading_pt":11.5,"chars_per_line":[30,33],"align":"left","indent_em":1.5} — Serifa Light on a 195 x 233 mm page; KDP floor 7 pt (10/min-7pt)
- **title_scale**: about 7:1 jump to body (title about 50 pt)
- **headline_face**: one heavy condensed face for every headline
- **heading**: claim title plus topic label; a question as title allowed
- **plain_heading_energy_in_the_picture**: true
- **definition_in_place**: true
- **caption_and_label**: tiny and equal; hierarchy by place not size

### colour roles
- **accent_cycle**: {"length":5,"neighbour_repeat":"never","fixed_neutrals":["black","white","#e0e0e0 sidebar"]}
- **box_colour_roles**: fixed per role; sibling terms share a coloured panel
- **hazard**: one colour
- **chapter_colour_coding**: contents, opener and footer share the chapter colour
- **ground_follows_art**: true
- **every_page_a_colour_field**: with the system constant
- **inverted_ink_page**: as a break
- **dark_page_contrast_rule**: true

### furniture
- **running_head_folio_see_also**: true
- **thumb_tab_index**: true
- **article_opener**: landmark spread or standard opener recipe
- **chapter_intro_icon_strip**: true
- **contents**: as a poster of claims
- **cover**: preview of contents; title as lettering art
- **back_matter**: sequence and catalogue page; index with visible letter heads; answers mirror exercises
- **front_matter**: with the working tools
- **cast**: recurring feature gives a character to follow; fixed jobs
- **progress_and_reward**: star-rated task in the sentence; sticker badge; certificate on the back

## Weak forms to reject
- Weak: Half-width figure and caption below; no spread structure. Instead: picture-first spreads on one grid with a fixed box vocabulary.
- Weak: Stacked callouts and long arrows. Instead: numbered dots and hairline leaders.
- Weak: Text block over 40 % of the page on raw art. Instead: plate flush to an art edge.

## Critic checks (26 apply; 13 blocker/high)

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

### `nonfiction-hero-share` (blocker, automatic)
Each nonfiction spread has a hero picture at 40 to 100 % of the spread with a text plate flush to an art edge.
- Pass: hero 40 to 100 % of the spread; one text plate flush to an art edge; picture-share rises as age falls (about 80 % for the youngest)
- Measure: PDF geometry
- Fix: rebuild the spread from the hero zone plus modules grid
- Evidence: 08/hero-anchored-to-edge-text-fills-remainder, 08/picture-first-text-second, 08/picture-share-rises-as-age-falls

### `nonfiction-text-block-share` (high, automatic)
No text block takes over 40 % of the page, and none sits on raw paint.
- Pass: at most 40 %; text on an opaque plate or a quiet area, never on raw paint
- Measure: PDF geometry plus colour stats
- Fix: cut the text or split it into modules and move the picture up
- Evidence: 08/no-pure-text-block-over-40-percent, 08/text-never-over-raw-paint, 06/text-on-opaque-plates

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
- `workbook-one-drawing-hand` (medium) — All art in the set is in one drawing hand.
- `nonfiction-labelled-drawing` (medium) — Explanations are labels on the picture, with hairline leaders and numbered dots, not separate text blocks.
- `nonfiction-landmark-rate` (medium) — Landmark openers occur at the budgeted rate and the grid never changes.
- `workbook-colour-no-neighbour-repeat` (low) — No accent hue repeats on consecutive items or facing pages.
- `nonfiction-grid` (medium) — Everything snaps to one grid.
- `nonfiction-body-type` (medium) — Body type stays in the measured band and above the print floor.
- `nonfiction-box-roles` (low) — Box colour roles are fixed and one colour is reserved for hazard.
- `nonfiction-one-idea-spread` (medium) — Each spread carries one idea and its payoff.
- `nonfiction-map-and-timeline` (low) — Maps and timelines use the right form.
- `nonfiction-back-matter` (low) — Back matter is complete and usable.
- `print-colour-ink` (medium) — Colour files obey the ink limits where the printer states them.
- `print-spine-text-page-count` (medium) — Spine text only at 80 pages or more.
- `print-locator-folios` (low) — Folios and locators match the page parity rule.
