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
  revision: 2
  createdAt: "2026-12-11T00:00:00Z"
  updatedAt: "2026-12-15T00:00:00Z"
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
2. Choose one template id from `packages/book-interiors/templates/`: for example `picture-book`, `board-book`, `early-reader`, `chapter-book`, `novel`, `activity-workbook`, `exercise-workbook`, `prompt-journal`, `illustrated-nonfiction`, `comic-graphic-novel`, `manga`, `webtoon`.
3. Build the page plan first. Each spread/page has a page type, a text zone, a word budget, and a beat. Keep the template's sequence rules: vary page types, alternate calm/loud and text-heavy/light beats, protect page turns, and reserve the text zone before art.
4. Reject the weak form immediately: one small centred picture with a caption band underneath, the same footprint on every page, or machine text laid over faces/detail. It is a blocker check (`small-picture-text-band`, `footprint-repeat-3`, `art-share-spread-floor`), not a style preference.
5. Use the `template_book.py` path for template-driven picture-led books (one physical page per sheet, spread-level art, measured quiet zones, embedded fonts). Use the flow path for planners/journals/workbooks when that fits the template's page system. Do not hand-fix exported CSS or HTML.

### Art direction and text placement

1. Brief every illustration by placement and use: spread/page/spot, aspect including bleed and gutter, the declared text zone (side and size), safe area, "no lettering, numbers, logos or watermarks", and a consistent drawing hand/cast for the book. Count fingers, limbs, windows and symmetric parts before keeping an image.
2. Choose the quiet zone from the art, not a universal box. Measure worst-pixel contrast on the final art inside the declared box; pick dark or light ink by measured contrast, and use a flat wash only where the art has no quiet zone. Never use a mean or source-art preview as proof.
3. Use one body paragraph style with generous leading and measure sized to the reading level; break lines by beat/clause/rhyme, not by box width. Keep text and faces out of the gutter keepout and off trim edges. Body type stays plain; display voice belongs to a few deliberate words or art.
4. Colour and decoration must do work: colour encodes meaning or beat, the accent cycle never repeats on neighbours, and ornaments/navigation furniture are designed rather than sprinkled. Paper/preview surfaces are paper, not pure screen white.
5. Judge the book as thumbnails for page rhythm/turn variation, at phone width for reading, and at full page/spread for type, contrast, and art fit. For picture-led books spend 2–4 event spreads and at least one wordless/text-light spread where the story needs it.


### Asset generation routes and styles

Do not guess how art should be generated. Read `packages/asset-generation` (or the dedicated skills `book-studio-cover-design` and `book-studio-illustration-design`): it declares the options (`image-tools-ai` for raster/painterly/photo/character art, `programmatic-vector` for geometric/type-led/diagram/ornament work, `live-type-composition` always for text, `deterministic-ops` for prep/checks, `prose-studio` for durable book prose), justified defaults, and 12 cover + 13 illustration styles referencing `templates/design/aesthetics`. Compose prompts and seeded form choices with `node packages/asset-generation/bin/generation.mjs compose ...`; covers default to multiple distinct style directions. Never treat the procedural placeholder art in test fixtures as generated illustration quality.

### Covers and print

Read `references/cover.md` for cover hierarchy, thumbnail/blur/type-audit judgment, and `references/print.md` for print handoff. The cover is a primary quality outcome: one focal point, live type (never model lettering), the title legible at 100 px tall, the art and title meeting once, and no filler slogans or invented marks. Use `packages/book-interiors` cover guidance and the scenario's cover composer/checks; do not copy vendor numbers into prose.

Keep print-correct output in Book Studio: use the shared printer profile data (`data/platforms.json`, `data/printers.json`), embedded fonts from `packages/design-fonts`, bleed/trim/margin geometry, and preflight. A screen preview is not a physical proof; when a physical run will be manufactured, the operator inspects a full-size proof before authorizing it.

### Critic loop and proof

1. Compose a complete edition (cover, every page/spread, PDF, EPUB) and run the automatic checks from `rules.json` + `packages/book-interiors/critic-checks.jsonl`. Fix blockers before judging beauty.
2. Use a fresh, calibrated critic that did not make the book. Compare it with the previous version and matched professional peers of the same type. Record exact version/hash, worst defects first with page numbers, and a brutal score. Operator ratings outrank any agent score and bind to the exact version.
3. Keep a version only if it beats the last; otherwise discard it and change the plan/art more substantially. Repair any critic-found pipeline defect in the generator/checker, not in an exported file.
4. Evidence belongs with the project: exact editions live in the Book Studio edition store (`~/.vrooli/data/vrooli/book-studio/editions`) with hashes and provenance. Research folders hold provenance/evidence only; do not let runtime paths point back into them.

### Anti-patterns

| Anti-pattern | Why it fails | Better |
|---|---|---|
| One generic flow chassis for every book | Interior feels like a document, not its type | Select the template id, page types, and type chassis from data |
| Small centred picture with caption below | The operator's named weak form | Full-bleed/spread art with a measured quiet zone, or art page + paper text page |
| Text in the same box on every page | Bland, breaks turn/beat | Let the template's page types and beat determine the zone; vary footprint |
| Model-drawn lettering on the cover | Unreadable/wrong/preflight failure | Generate art with "no lettering"; set live type in code |
| Copying numbers into a skill/prompt | Drifts from data and sources | Query `packages/book-interiors` and `rules.json`; regenerate from data |
| Fixing an exported PDF/HTML by hand | The defect returns on the next book | Fix the page plan, geometry data, renderer, or check, then re-export |
