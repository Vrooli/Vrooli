---
name: "book-studio-book-design"
description: "Design complete, type-specific books from the shared book-interiors templates, page systems, and critic checks."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["book", "cover", "picture-book", "print", "workbook", "comic", "typesetting"]
  icon: "book-open"
  status: "active"
  revision: 4
  createdAt: "2026-12-11T00:00:00Z"
  updatedAt: "2026-12-21T00:00:00Z"
  requires:
    scenarios: ["book-studio"]
    commands: []
  origin:
    kind: "authored"
---
## Practice focus: Book design

Make books that look and work like the best real books of their type, not a document with pictures. The operator's bar: "high-quality books that build the design and placement of text as part of the design." The whole book must be beautiful, useful, and judged as a complete edition.

This skill carries judgment only. Numbers, page types, layouts, type sizes and checks live in `packages/book-interiors` and `scenarios/book-studio/api/src/book_studio/engine/`:

- `node packages/book-interiors/bin/rules.mjs templates list`
- `node packages/book-interiors/bin/rules.mjs templates get <type> --json`
- `node packages/book-interiors/bin/rules.mjs checks list --applies <type> --severity blocker`
- `node packages/book-interiors/bin/rules.mjs checks show <slug>`

Read `references/index.md` and the reference for the exact book type before designing or generating. Those references are generated from the package; never copy numbers into prompts or code by hand. If a new book type is added to `packages/book-interiors/templates/`, regenerate the catalog and references and the new type is available to the renderer, checks, Prose Studio, and this skill.

### Start from the book type, not one chassis

1. Name the reader, the task they perform with the book, the age/level, the format (trim, page count, colour/ink, printer profile), and the output formats before writing or making art.
2. Choose one template id from `packages/book-interiors/templates/`: for example `picture-book`, `board-book`, `early-reader`, `chapter-book`, `novel`, `activity-workbook`, `exercise-workbook`, `prompt-journal`, `illustrated-nonfiction`, `comic-graphic-novel`, `manga`, `webtoon`, or `interactive-lesson` for web-first staged/chaptered lessons with a print companion. For interactive editions use the dedicated `book-studio-interactive-design` skill and `interactive_builder`.
3. Build the page plan first. Each spread/page has a page type, a text zone, a word budget, and a beat. Keep the template's sequence rules: vary page types, alternate calm/loud and text-heavy/light beats, protect page turns, and reserve the text zone before art.
4. Reject the weak form immediately: one small centred picture with a caption band underneath, the same footprint on every page, or machine text laid over faces/detail. It is a blocker check (`small-picture-text-band`, `footprint-repeat-3`, `art-share-spread-floor`), not a style preference.
5. Use the `template_book.py` path for template-driven picture-led books (one physical page per sheet, spread-level art, measured quiet zones, embedded fonts). Use the flow path for planners/journals/workbooks when that fits the template's page system. Do not hand-fix exported CSS or HTML.

### Read from the cover to the first independent action

Give a cold reader the front, back and opening in order. Ask what drew them in, what changes for them, where to start and how they will find their way back. Record the page that supplies each answer. A contents page or welcome heading alone answers none of those questions.

For a field journal, try an intriguing sighting, a filled example and a short route from first visit to seasonal comparison before asking for a patch. For instruction, demonstrate a real problem through a worked scene before practice. For a story, let a character's need pull the reader through the turn.

Compare the cover, strongest spread, first appearance, return after a scene change and ending side by side. Trace the cast silhouettes, relative scale, recurring landmarks, paper edges and light. Mark unexplained changes by spread, repair from the same references and repeat across the entire sequence. A preferred cover gives direction without approving the interior.

### Art direction and text placement

1. Brief every illustration by placement and use: spread/page/spot, aspect including bleed and gutter, the declared text zone (side and size), safe area, "no lettering, numbers, logos or watermarks", and a consistent drawing hand/cast for the book. Count fingers, limbs, windows and symmetric parts before keeping an image.
2. Choose the quiet zone from the art, not a universal box. Measure worst-pixel contrast on the final art inside the declared box; pick dark or light ink by measured contrast, and use a flat wash only where the art has no quiet zone. Never use a mean or source-art preview as proof.
3. Use one body paragraph style with generous leading and measure sized to the reading level; break lines by beat/clause/rhyme, not by box width. Keep text and faces out of the gutter keepout and off trim edges. Body type stays plain; display voice belongs to a few deliberate words or art.
4. Colour and decoration must do work: colour encodes meaning or beat, the accent cycle never repeats on neighbours, and ornaments/navigation furniture are designed rather than sprinkled. Paper/preview surfaces are paper, not pure screen white.
5. Judge the book as thumbnails for page rhythm/turn variation, at phone width for reading, and at full page/spread for type, contrast, and art fit. For picture-led books spend 2–4 event spreads and at least one wordless/text-light spread where the story needs it.


### Asset generation routes and styles

Do not guess how art should be generated. Read `packages/asset-generation` (or the dedicated skills `book-studio-cover-design`, `book-studio-illustration-design` and `book-studio-interactive-design`): it declares the options (`image-tools-ai` for raster/painterly/photo/character art, `programmatic-vector` for geometric/type-led/diagram/ornament work, `live-type-composition` always for text, `deterministic-ops` for prep/checks, `prose-studio` for durable book prose, `interactive-web-book` + `browser-print-pdf` for web-first interactive lessons/readers with print companions), justified defaults, 28 cover + 28 illustration styles referencing `templates/design/aesthetics`, and 3 interactive delivery styles (query live with `node packages/asset-generation/bin/generation.mjs styles list` and `interactive list`). Compose prompts and seeded form choices with `node packages/asset-generation/bin/generation.mjs compose ...`; covers default to multiple distinct style directions and interactive books default to two deliberate variants. Never treat the procedural placeholder art in test fixtures as generated illustration quality.

### Workbook composition

Use Fieldwork’s editorial approach for digital workbooks, print companions and companion posters. Compose the opener as a poster. Pair a decisive crop with a live headline whose line breaks follow the shape of the quiet space. For example, leave a red canoe visible against open water, pick up its red in the lesson number and align the caption with the prompt below. Carry that alignment and accent into practice pages, giving the largest share of space to the reader’s work. Choose imagery and type for this subject and audience.

Check the sequence at thumbnail size for a clear change of pace from opener to exercise. At reading size, try a full response and check that the prompt stays legible and the answer has room.

### Native book structure, interiors and text quality

- **Print a real book's matter, not internal reports.** Front matter runs half-title → title page → copyright page → dedication/foreword; back matter carries source notes, further reading, glossary, facilitator/reading-group notes and author/illustrator notes. Never print proof-system provenance, build hashes or "private proof" disclaimers as book pages — those belong in metadata/receipts/review UI. The 2026-12-15 review flagged internal edition pages as a reason books did not feel native.
- Every spread of an illustrated book should carry designed art (full-bleed spread, art page + illustrated text page, inline art/plate, or a deliberate spot/vignette on a text page). Story/picture-book illustrations come from `image-tools` image generation (see `book-studio-illustration-design`); programmatic vector is for labelled diagrams/charts/ornaments only. Text-only pages must still be designed as real book pages: tinted paper grounds, running heads, cards/tables/boxes, drop caps, folios and deliberate measure/leading — never default body text dropped on a white page.
- **Children's picture books** use storybook typography on warm paper for text pages, with a deliberate large illustration or arch/vignette spot on each text page and text laid out to sit cleanly with art (no tiny label box over a busy spread). Text on full-bleed art must pass measured contrast; prefer calm zones and a soft paper scrim only where needed. Do not shrink text pages to a corner spot + empty page. Story-page type size comes from layout data (`story_text_pt`, currently 24pt) and every non-wordless text page with a `text_page_spot` must render its spot (no `skip_spreads` blank-page exception).
- **Early readers** use the template's large reading type (40pt on the square page), warm designed paper text pages with an accent rule, and a centred oval balloon wash on `BP` pages; keep one short decodable sentence on `S1` spreads, put a wordless `WL` spread at the emotional pivot, and include read-together, word-list and talking-point back matter. Enable a new template's type chassis with dedicated CSS/data in `template_book.py`/`book_type_pages.json` rather than letting generic flow CSS represent it.
- **Literary novels** fill pages with real chapter text, chapter openers, scene-break ornaments, running heads, drop caps and consistent margins; keep any plates deliberate.
- **Workbooks / textbooks** follow a curriculum: explanation/pattern lessons → practice reviews/quizzes/writing → answer key/worked answers, with writing space sized for the hand and pages visibly designed as part of a sequence. Don't scatter answer keys next to the questions or leave a page mostly blank below two boxes.
- **Technical nonfiction** separates observational plates (AI raster, no lettering) from data diagrams (programmatic SVG with live labels, caption and printed source). Read `references/technical-nonfiction.md` before authoring one: include a scale/evidence note, approximate-value language, glossary, further reading and a check against trusted sources. Never let model-generated visuals imply unsupported facts.
- Author/branding comes from project config (`scenarios/book-studio/config/project.json`, default `Matt Halloran`) and appears on title pages/colophons; cover typography/effects come from style data. Check that title panels do not hide the art, use multiple cover/interior directions, and group earlier/primitive editions under the primary book as history rather than presenting them as separate deliverables.

### Covers and print

Read `references/cover.md` for cover hierarchy, thumbnail/blur/type-audit judgment, and `references/print.md` for print handoff. The cover is a primary quality outcome: one focal point, live type (never model lettering), the title legible at 100 px tall, the art and title meeting once, and no filler slogans or invented marks. Use `packages/book-interiors` cover guidance and the scenario's cover composer/checks; do not copy vendor numbers into prose.

Keep print-correct output in Book Studio: use the shared printer profile data (`data/platforms.json`, `data/printers.json`), embedded fonts from `packages/design-fonts`, bleed/trim/margin geometry, and preflight. A screen preview is not a physical proof; when a physical run will be manufactured, the operator inspects a full-size proof before authorizing it.

### Production snapshot, review ledger and guidance posture

Every build records an immutable production snapshot (`book_studio.snapshot` → `quality/snapshots/<edition>.json`) and the project quality ledger (`book_studio.quality`) owns structured review. Query them instead of relying on temporary feedback files:

- `book-studio quality snapshots` and `book-studio quality snapshot <edition-id> --json` show exactly what made an edition: template, styles, routes, models, fonts, resolved form axes with `set`/`random`/`default`/`unrecorded` sources, seeds, skills (with `SKILL.md` digests), deviations and unknown fields. Legacy flow-path editions enrich from their retained `engine-manifest.json`/`customization.json`/figures; fixed-layout handoffs are classified honestly.
- **Existing verdicts are evidence too.** `book-studio quality sync` rebuilds snapshots and imports exact operator/critic deliverable verdicts with notes or revision decisions into structured findings (`book-studio quality import-verdicts` for a targeted run). Imports preserve source hashes, stay idempotent and do not double-count trust ratings; triage their unknown root cause deliberately.
- **Run `book-studio quality check <edition-id>` before and after a build.** It lists own and shared open findings (matched by production features, confirmed `shared_entity` or linked editions) and provenance warnings as `pass`/`warn`/`blocked`. The builder records this check automatically; a shared blocker on a related book is a real risk even when your edition's own audit passed.
- **Guidance posture is explicit and recorded.** `strict` follows the selected recipe closely; `adaptive` (default) treats skills/styles as the starting route and adapts when evidence says something better; `open` treats them as reference material and asks for deliberate departures to be logged. Active proof/interactive configs declare `guidance: {posture, skills, deviations}` explicitly; builders persist it in the edition so `quality sync` keeps the recorded posture. Resolve the ready-to-use prompt with `book-studio quality prompt --posture <strict|adaptive|open> --template <type> --ambition "<destination>"` (or `--edition <id>` to include recorded guidance and open review findings). Skills are launchpads, not ceilings; hard invariants (rights, no lettering in art, print/export gates, accuracy) still bind in every posture. Why and where the practice comes from: `docs/guides/guidance-postures.md`.
- **Put review in the ledger, not in a chat or HTML file.** Use `/review` in Book Studio or `book-studio quality add <edition-id> "<statement>" --facet cover,typography --severity ... --root-cause <class> --shared-entity <key>`. A finding is one feedback message: it may file under several facets (`facets`, in order), rate several aspects (`--ratings overall=6,cover=4`), point at parts of the book with marks (`--marks '[{"type":"spread","spread":2,"page":7,"region":{"x":0.12,"y":0.2,"width":0.3,"height":0.18},"asset":"spreads/spread-02.png"}]'`) and name uploaded attachments; facets, title and triage defaults are derived when omitted (`docs/reference/feedback-api.md`). When you read findings (`quality check`, `quality prompt --edition`), act on every facet, rating and mark: each mark row says which cover, spread, page and box or pin to look at, and a `crop_attachment_id` is the marked area as an image. A facet the operator rated at or above `auto_flag.clear_rating` is fine and brings no propagation. Facets, severities, decisions, statuses, root-cause classes, propagation rules, shared-entity prefixes, facet inference, guidance defaults, trust policy and check policy live in `scenarios/book-studio/config/quality.json`.
- **Find related books before duplicating feedback.** A blocker/high finding or a `revise`/`reject` decision automatically creates investigation flags on related retained editions that share an anchor production feature or confirmed shared entity (`config/quality.json` `auto_flag.flag_decisions`; `book-studio quality flags`, or the Flags panel/queue in `/review`); open blocker/high flags block the related edition's check until investigated, resolved or dismissed with a note. The `/review` supply-chain panel shows each edition's cover/illustration styles, routes, models, seeds, `set`/`random`/`default`/`unrecorded` axis sources, generation timeline and notes, and its reader opens the cover-first whole-book proof (`proof/whole-book`); use those instead of guessing what was configured. `book-studio quality propagate <finding-id>` explains candidates, and you can confirm affected editions with `book-studio quality update <finding-id> --linked-editions <edition-id>` (or the `/review` Mark affected button) before regenerating. Set `root_cause.shared_entity` (for example `cover-style:gouache-storybook-cover`, `template:picture-book`, `skill:book-studio-illustration-design`) so checks, flags, propagation and trust connect the cause across books.
- **Trust states are evidence-backed.** `book-studio quality trust --json` joins audit results, open findings and calibrated operator/critic ratings (ledger ratings, deliverable verdicts and imported exact-review manifests) under `trust_policy` in `config/quality.json`; each row carries its rating summary and reasons. Uncalibrated critic scales and single-brief evidence remain `experimental` rather than `verified`.
- **Fix the owner, not the exported file.** Move a finding to `fixed` with `--fix-edition <new-edition-id>` and a resolution note only after the shared renderer/style/check/skill or source change is verified; `verified` is for a re-review of the exact fixed edition. Use `book-studio quality causes` to see open root-cause groups, owners and affected editions; use `book-studio quality compare <from> <to>` to inspect exactly what changed between snapshots; use `book-studio quality verify <finding-id>` to inspect the fix edition's audit, blockers, relevant anchor changes and fix check before marking verified. Historical editions may show `unrecorded` guidance or missing job fields; that is honest partial provenance, not a reason to invent values. Offline `book-review-feedback/v1` exports import through `python3 -m book_studio.quality import-review`.
- **Release packets include the quality gate.** `book_studio.releases` refuses to prepare an operator-approved release packet while an open blocker affects the edition (own or shared); resolve the root cause or record the operator's accepted disposition on the finding first, then prepare. The release brief and packet carry the exact quality check snapshot/evidence.

### Critic loop and proof

1. Compose a complete edition (cover, every page/spread, PDF, EPUB) and run the automatic checks from `rules.json` + `packages/book-interiors/critic-checks.jsonl`. Fix blockers before judging beauty. For a complete reproducible print proof build, use the project-owned builder: `PYTHONPATH=api/src python3 -m book_studio.proof_builder <config.json>` from `scenarios/book-studio` (config names the template source, package version, cover specs/directions and work dir). It packages, composes covers, renders previews, runs `proof_audit`, retains the edition, ingests `/proofs` and refreshes the catalog. For an interactive/web-first edition use `python3 -m book_studio.interactive_builder <config.json>` (lesson JSON, style ids, two variants, work dir and catalog), which emits HTML+print PDF+EPUB, audit/browser checks and retains editions in the store. Never leave proof orchestration in `/tmp` scripts.
2. Use a fresh, calibrated critic that did not make the book. Compare it with the previous version and matched professional peers of the same type. Record exact version/hash, worst defects first with page numbers, and a brutal score. Operator ratings outrank any agent score and bind to the exact version.
3. Keep a version only if it beats the last; otherwise discard it and change the plan/art more substantially. Repair any critic-found pipeline defect in the generator/checker, not in an exported file.
4. Evidence belongs with the project: exact editions live in the Book Studio edition store (`~/.vrooli/data/vrooli/book-studio/editions`) with hashes, package assets, covers, audit and provenance; derived proof-library presentation data lives in Book Studio's bounded `proofs` cache store and is served by `/api/proofs` in the `/proofs` app view. Research folders and temporary `artifacts/` bundles hold provenance only; ingest/retain into the project store before presenting. Never point runtime paths back into research or temporary artifact folders.

### Anti-patterns

| Anti-pattern | Why it fails | Better |
|---|---|---|
| One generic flow chassis for every book | Interior feels like a document, not its type | Select the template id, page types, and type chassis from data |
| Small centred picture with caption below | The operator's named weak form | Full-bleed/spread art with a measured quiet zone, or art page + paper text page |
| Text in the same box on every page | Bland, breaks turn/beat | Let the template's page types and beat determine the zone; vary footprint |
| Model-drawn lettering on the cover | Unreadable/wrong/preflight failure | Generate art with "no lettering"; set live type in code |
| Copying numbers into a skill/prompt | Drifts from data and sources | Query `packages/book-interiors` and `rules.json`; regenerate from data |
| Fixing an exported PDF/HTML by hand | The defect returns on the next book | Fix the page plan, geometry data, renderer, or check, then re-export |
| Using SVG shapes as picture-book illustration | 2026-12-15 review called the vector Rain interior a significant regression | Generate scene art with image-tools in the book's painterly/collage hand; keep SVG for labelled diagrams/ornaments |
| Printing internal proof provenance pages | Makes a book feel like a build report, not a published edition | Put provenance in metadata/receipts; print author notes, sources, glossary and reading-group material |
| Copying the web lesson straight to print | Print needs page rhythm, writing lines, separate answer keys and trimmed chrome | Design the print companion from the same structured lesson data: workbook pages, ruled space, answer-key section |
| Letting the cover's abstract AI object be "explained" by type | Reads as hallucinated rather than intentional (Swiss cover review) | Regenerate a clear subject and compose with poster discipline |
