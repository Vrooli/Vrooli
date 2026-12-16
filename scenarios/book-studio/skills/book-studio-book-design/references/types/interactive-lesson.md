# Interactive staged lesson / web-first reader

Type id: `interactive-lesson` · audience: Learners and readers using a phone-first educational edition, with a clean print companion for the same content · reading level: `workbook` · source: `templates/interactive-lesson.json`

This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get interactive-lesson --json`.

## Page system

| Page type | Role | Share | How it looks |
|---|---|---|---|
| `cover` | opening | 1 page | Title, subtitle, series/issue, one strong illustration; live type only. |
| `intro` | setup | 1 page | Narrative introduction, end goal, how-to-practise note and direct answer-key link. |
| `scene` | teaching context | 1-2 pages | Time/place kicker, setup, a quoted line and an illustration; starts the task. |
| `rule` | worked teaching | 1 page | Short rule lead, 2 worked contrasts with notes and one recovery tip. |
| `choice` | bounded practice | 1 page | Two plausible replies; feedback explains consequences; answer page keeps the reason. |
| `write` | production practice | 1 page | Prompt with labelled writing area and ruled lines in print. |
| `transfer` | independent use | 1 page | New unaided prompt with revealable check and no clues. |
| `keys` | answer/model | 1 page | Model reply, reasons, transfer check and clear/restart control; directly linked from tasks. |

### Sequence rules
- **intro-before-practice** — The cover and introduction (with a clear goal and how-to) appear before any exercise or choice.
- **two-variants** — Generate two deliberate variants by default (for example call-first vs rule-first, or two design styles); never assume one sample is enough for comparison.
- **direct-answer-route** — Each task page links to its answer/model and each answer block links back; contents includes the key.
- **bounded-feedback** — A wrong choice explains the consequence and invites another try; a correct choice confirms why it works.
- **transfer-last** — End the lesson with an unaided transfer question whose check can be revealed in place.
- **print-from-same-source** — The print companion is rendered from the same lesson JSON and style; controls disappear and answers/writing lines appear on paper.

### Randomise within invariants
- **layout** (`layout`) — choices ["staged","chapters"]; staged for lesson workbooks; chapters for long-form readers
- **page_order** (`page_order`) — choices ["call-first","rule-first","style-variant"]; keep cover/intro first and keys after practice; vary the teaching/practice order deliberately between variants
- **style_id** (`style_id`) — choices ["cafe-roleplay-lesson","workbook-staged-writer","field-guide-reader"]; must match layout mode and be a style id in packages/asset-generation/styles/interactive.json
- Invariant **offline** — The emitted HTML stays self-contained and works without a network or account.
- Invariant **no-eval** — No eval/new Function or inline handlers; the page runs under a no-eval CSP.
- Invariant **direct-answers** — Every exercise/model answer remains reachable from its task and contents.
- Invariant **print-parity** — Every staged page appears in the print PDF and keys/writing space are visible on paper.

## Design parameters

### delivery and formats
- **primary_format**: one self-contained offline HTML document; no server, account or remote asset — The web edition is the starting point because the operator can judge interaction and phone design directly; the print companion is derived from the same source and CSS.
- **companion_formats**: ["clean print PDF from the same HTML and print CSS","simple companion EPUB"] — HTML, PDF and EPUB share one lesson source and style id; no second authoring pass.
- **hosting**: none required; file may be opened locally or hosted later as an explicit separate decision — Progress and responses stay in the open tab/browser only.
- **alternatives_per_round**: 2 — Default to two deliberate variants (sequence, design style or both) so the operator compares rather than rating one sample.

### page and lesson sequence
- **web_layout**: staged pages on phone-first measure (about 560 px max) or chapters with a sticky contents rail
- **unit_module**: cover → intro/goal → scene or rule → practice (choice or writing) → answer/model → transfer
- **page_variety**: vary page types by beat; never one text/box chassis for the whole lesson
- **answer_routing**: every exercise or writing prompt has a direct link to its answer/model and a return link; contents includes the answer key — Operator review of Say It Clearly at Work v0.2.5 scored navigation 1/2 because readers had to search for the answer key.
- **intro_required**: true — The operator explicitly said a book cannot just jump into exercises; include an introduction, goal and how-to-practise page before practice.
- **transfer_question**: end with one unaided transfer task and a revealable check — Separates practice of the taught pattern from independent use.

### interaction modules
- **choice_feedback**: two or more plausible options; selecting one marks aria-pressed and writes a bounded explanation to a role=status live region — Correct confirms the consequence; wrong explains why and invites a retry. Never just 'wrong'.
- **writing_area**: labelled textarea on screen; ruled writing lines of 12-14 mm (about 25 pt) on paper — Writing is retained while navigating pages in the open tab and echoed on the model/answer page when available.
- **model_reveal**: answer page shows one model reply plus why/what to listen for; paper edition keeps it visible
- **interactive_figure**: optional configurable interactive figure/simulator with keyboard controls, aria-live status and a print representation — Progressive enhancement: the teaching content and worked example remain readable without it.
- **navigation**: explicit Back/Next plus page position; focus moves to the page heading on navigation; no keyboard trap — Do not rely on gesture-only navigation.

### format, accessibility and print
- **self_contained**: inline CSS, JS and SVG only; no remote scripts, stylesheets, fonts, images or analytics — Works offline and under strict preview sandboxes.
- **no_eval**: no eval, new Function, dynamic code execution or inline event handlers — Web Console HTML preview serves a no-eval CSP; pages must work under it.
- **accessible_svg**: illustrative SVG is aria-hidden or role=img with title/description; figures never carry essential text only in the image — SVG illustrations support the lesson; the words are live HTML.
- **focus_and_motion**: visible :focus-visible outline, reduced-motion handling, no flashing motion
- **print_css**: one physical page per staged page with @page trim, print color adjust, controls hidden, writing lines and answer keys visible — Trim is 6x9 for staged lessons and letter for long-form field guides unless the style overrides it.
- **print_page_fit**: content must not overlap the footer; avoid blank pages and keep figures/exercises with their answer keys

## Weak forms to reject
- Weak: A generic scrolling document with one text block and a list of questions at the end. Instead: Staged or chaptered pages with varied page types, bounded feedback and a directly linked worked key.
- Weak: An interactive page with no printable edition or blank printed pages. Instead: Print CSS and Chromium PDF from the same lesson JSON, checked for trim, page count and footer clearance.
- Weak: A web page that depends on a server, remote fonts or eval(). Instead: Self-contained offline HTML with inline CSS/JS/SVG and no eval, compatible with the Web Console preview CSP.

## Critic checks (7 apply; 6 blocker/high)

### `interactive-self-contained-offline` (blocker, automatic)
The interactive edition is one self-contained offline document with no remote assets and no eval.
- Pass: zero remote asset references, zero eval/new Function calls and zero inline event handlers; only source hyperlinks may be external
- Measure: HTML structural audit (interactive_book.audit_html)
- Fix: inline every stylesheet, script and SVG; remove remote fonts/analytics; use addEventListener and data attributes
- Evidence: 10/bleed-all-or-nothing

### `interactive-direct-answer-route` (blocker, automatic)
Every exercise and writing prompt has a direct path to its answer or model and a return path.
- Pass: contents links every page/chapter and key; every task page links to a keys/answer anchor; every answer block returns to its task
- Measure: HTML link graph audit
- Fix: emit direct answer links from the lesson/page data instead of asking readers to scroll or search
- Evidence: 06/unit-module-fixed-order, 06/worked-example-ghosted

### `interactive-choice-bounded-feedback` (high, automatic)
Choice questions give bounded, explanatory feedback instead of only right/wrong.
- Pass: at least two plausible options, one valid correct index, distinct confirmation and retry explanations, and a status region that updates on selection
- Measure: lesson JSON validation plus Playwright click checks
- Fix: write one consequence-based explanation for the correct reply and one for the common mistake; render to role=status
- Evidence: 06/worked-example-ghosted

### `interactive-writing-space-and-retention` (high, mixed)
Writing practice has real space on screen and paper, and typed practice survives navigation in the open tab.
- Pass: every write prompt has a labelled textarea and 12-14 mm eq. print lines; text remains after moving to another page and back
- Measure: HTML/browser check plus print CSS review
- Fix: render labelled textareas with paper line blocks and keep draft values in page state
- Evidence: 06/answer-space-is-a-prop

### `interactive-print-companion-valid` (blocker, automatic)
The print companion comes from the same lesson and style and has correct pages, trim, keys and no control chrome.
- Pass: page count equals staged pages (or verified chapter pages), media box matches style trim, no phone controls, keys/answers visible and content clears the footer
- Measure: Playwright PDF plus pypdf/PDF preview checks
- Fix: fix print CSS and lesson content mapping; never hand-edit the exported PDF
- Evidence: 10/bleed-all-or-nothing

### `interactive-phone-fit-and-navigation` (high, automatic)
The web edition fits phones, moves focus on navigation and does not trap or skip the reader.
- Pass: no horizontal overflow at any viewport; first Back disabled/hidden; Next reaches keys and can restart; focus lands on the new heading
- Measure: Playwright browser checks
- Fix: fix the page shell/CSS measure, size controls to at least 44 px and move focus to the visible heading on page change
- Evidence: 06/page-type-ratio

### Other applicable checks
- `interactive-accessibility-and-progressive-enhancement` (medium) — Figures, controls and feedback are usable with keyboard and assistive technology, and the lesson remains readable without interaction.
