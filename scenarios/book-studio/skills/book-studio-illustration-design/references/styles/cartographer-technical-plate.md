# Cartographer / Technical Plate (`cartographer-technical-plate`)

Precise maps, diagrams and technical plates built with deterministic line hierarchy.

Role: `illustration` · medium: `vector` · book types: `illustrated-nonfiction`, `exercise-workbook`, `chapter-book`, `novel`, `activity-workbook`, `interactive-lesson` · image-tools preset: `book_art_line_art`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-blueprint-grid` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-contour-lines` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Technical cartographic plate illustrating {subject}. Precise line hierarchy, clean contour/route/plan drawing, restrained two-ink or blue-and-cream palette, measured tick marks and diagram clarity, subtle paper texture. {palette} {grid} {surface} Keep labels out of the rendered image file: leave clear label space only for live typesetting; no lettering, numbers, stamps or signature.
```

Negative: painterly smudge, messy sketch, photo, 3d render, random ornament, baked labels, lettering, text, numbers, watermark, signature, frame

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `blueprint`, randomize `true`): `blueprint` = blue line and pale blue-white ground | `sepia-chart` = sepia and warm ivory chart paper | `two-ink-map` = dark ink and one muted accent on cream
- **grid** (default `route-map`, randomize `true`): `route-map` = a clear route/contour map with calm label pockets | `technical-section` = a precise technical section/elevation drawing | `plan-diagram` = a diagrammatic plan with measured modules and arrows
- **surface** (default `clean-paper`, randomize `true`): `clean-paper` = clean archival paper with subtle grain | `blueprint-grid` = faint blueprint grid and crisp technical line | `soft-print` = gentle letterpress/print texture

## Routes

- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- vector-crispness
- no-lettering-in-art
- diagram-clarity
- quiet-zone-clear

## Evidence / references
- design-intelligence L12 surfaces#blueprint-grid
- book-interiors 08/illustrated-nonfiction-grid
- book-interiors 10/print-specs

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style cartographer-technical-plate --title "<title>" --subject "<subject>" --seed 1 --json
```
