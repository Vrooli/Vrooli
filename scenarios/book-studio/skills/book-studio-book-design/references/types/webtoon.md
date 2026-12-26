# Webtoon (vertical scroll episode)

Type id: `webtoon` · audience: teen and adult; read on a phone · reading level: `none (screen format; print only after conversion)` · source: `templates/webtoon.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get webtoon --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `beat` | one beat of 700-1500 px | most of the episode | Panels and white pad. |
| `wordless-open` | wordless opening run | optional | Silent opening. |
| `fade-slice` | fade or ground change | scene boundary | Colour ground changes with mood. |
| `cutaway` | object cutaway | scene break | Object as scene break. |
| `text-only` | text-only strip panel | rare | Black ground. |

### Sequence rules
- **cold-open** — Cold open before the logo.
- **reveal** — Reveal by scroll length.
- **rhythm** — Close-up rhythm; dialogue scene length.
- **thumbnail** — Plan balloons at thumbnail.

### Randomise within invariants
- **canvas width** (`canvas and files.canvas_width_px`) — choices [690,700,800]
- **beat height** (`flow.beat_height_px`) — range [700,1500]
- **cold open share** (`flow.cold_open_pct_of_episode`) — range [25,40]
- **width tiers mix** (`panels.width_tiers_pct`) — choices ["full","wide","narrow"]
- **title card** (`flow.title_card`) — choices ["title card","scroll reveal","none"]
- Invariant **cut-in-white** — cuts never pass through a panel, balloon or SFX
- Invariant **file-cap** — slice at most 1280 px and 2 MB

## Design parameters

### canvas and files
- **canvas_width_px**: 800 — 690 and 700 also observed
- **slice_max_height_px**: 1280
- **file_cap**: {"per_slice_MB":2,"per_episode_MB":20,"format":"JPEG"} — episodes in the corpus exceed it (05/observed-episodes-exceed-file-budget)
- **work_files**: layered, not JPEG
- **compression**: compress only when needed; one setting for the whole episode or series
- **strip_length**: about 76 to 206 widths
- **episode_length**: {"panels":[40,50]}
- **simple_panel_height**: see the item
- **simple_panel_height_px**: [500,700] — above 1200 px the reader must scroll; very tall panels are for reveals

### flow
- **cut_rule**: cut only inside white pads; never through a panel, balloon or SFX
- **white_is_the_timer**: true
- **beat_height_px**: [700,1500]
- **cold_open_pct_of_episode**: [25,40] — before the logo
- **reading_flow**: top to bottom; a slice is not a page
- **title_card**: forms table; optional
- **front_matter_slices**: content notice first; dateline and label boxes
- **ending**: ending card; callback ending; optional sponsor slot

### panels
- **width_tiers_pct**: {"full":100,"wide":[65,90],"narrow":[25,40]}
- **border_weight**: by the border-weight table
- **break_frame**: climax only
- **skewed_panels**: for conflict
- **toolbox**: cutout on white, panel within panel, stitching balloon
- **ground_mode**: ground colour is a mood switch
- **white_void_needs_reason**: true
- **border_weight_px**: {"light_ground":[2,5],"dark_ground":"thicker, 3-5 px white on black"}

### lettering
- **dialogue_cap_height_pct_of_width**: 3 — 20-28 px at 800 px; verify against the item
- **sfx_size_pct_of_width**: {"ambient":[8,20],"loud":[25,80]}
- **balloon**: sits in the white above the panel; tail dips into the art; overlaps a quarter to a third
- **speaker**: identified by style, not tail
- **caption**: in the gap between panels
- **two_voices**: two faces for two voices
- **sfx_rules**: two tiers; colour rule; follows motion; letters can split across slices
- **system_ui**: nearest-neighbour pixel UI; system message plates; status window
- **text_scroll_rhythm**: text speed is the scroll speed
- **dialogue_text_height_px_at_800**: {"text_height":[30,60],"cap_height":[20,28]} — the harder the face, the larger; test at phone width

### colour
- **colour_script**: by place; glow follows scene
- **timeline_grade**: grade as narrator
- **fade_slice**: fade slice length per the item
- **fade_slice_px**: {"ground_fade":[250,600],"black_to_white_between_scenes":[300,500],"smear":100} — alpha gradients so the next slice white shows through

## Weak forms to reject
- Weak: Converted PDF pages sliced from the strip. Instead: redesign for the page; do not slice (05/convert-redesign-do-not-slice).

## Critic checks (10 apply; 6 blocker/high)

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

### `webtoon-canvas-spec` (blocker, automatic)
The canvas and slices meet the upload spec.
- Pass: width 800 px (690 and 700 observed); slices at most 1280 px tall; JPEG under 2 MB each and 20 MB per episode
- Measure: file metadata
- Fix: resize and recompress with one setting for the episode
- Evidence: 05/webtoon-upload-file, 05/webtoon-canvas-widths, 05/webtoon-slice-heights, 05/webtoon-file-size-caps, 05/webtoon-compression-ladder

### `webtoon-cut-in-white` (blocker, automatic)
Slices are cut only inside white pads.
- Pass: the cut row is background in every column (no panel, balloon or SFX crossed)
- Measure: colour stats (row at each slice boundary)
- Fix: move the cut into a pad
- Evidence: 05/cut-only-in-white, 05/slice-is-not-a-page

### `webtoon-text-size` (high, automatic)
Dialogue text is readable at phone width.
- Pass: dialogue cap height 20 to 28 px (2.5 to 3.5 % of width), text height 30 to 60 px; SFX 8 to 20 % of width ambient, 25 to 80 % loud
- Measure: OCR boxes
- Fix: scale the lettering
- Evidence: 05/webtoon-text-height-in-file, 05/webtoon-text-size-default, 05/sfx-size-by-loudness, 04/webtoon-sfx-size

### Other applicable checks
- `webtoon-beat-and-white` (medium) — White space times the beats.
- `webtoon-cold-open` (low) — A cold open runs before the title.
- `webtoon-balloon-in-white` (medium) — Balloons sit in the white above the panel and dip into the art.
- `webtoon-width-tiers` (low) — Panels use the three width tiers.
