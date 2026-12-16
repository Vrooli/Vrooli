# Wordless Town Map Illustration (`wordless-town-map-illustration`)

Illustrated town or neighbourhood map with legible routes and landmarks but no baked labels.

Role: `illustration` · medium: `either` · book types: `chapter-book`, `novel`, `illustrated-nonfiction`, `prompt-journal`, `activity-workbook`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-contour-lines` (from `templates/design/aesthetics`)
- `poster-look-fusions#poster-look-fusions-colour-woodblock-prints-c-1760-1860` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Illustrated wordless town map for a page about {subject}. Clear hand-drawn streets, blocks, river, bridges and tiny landmark buildings, elegant line and limited watercolour wash, generous paper margins and a clear route. {palette} {detail} {surface} Render no place names, street labels, letters, numbers, compass letters or legend text.
```

Negative: fake place labels, street signs with words, text, numbers, compass letters, cluttered legend, photorealistic satellite, political borders with text, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **detail** (default `river-town`, randomize `true`): `river-town` = a compact river town with bridges, a market square and winding side streets | `harbour-town` = a small harbour town with quays, a lighthouse and narrow lanes | `hill-town` = a hill town with terraced streets, paths and a clock tower
- **palette** (default `parchment-teal-ochre`, randomize `true`): `parchment-teal-ochre` = parchment cream, teal water and ochre land | `slate-sage-cream` = slate water, sage land and cream highlights | `ink-rose-sand` = ink blue, dusty rose and warm sand
- **surface** (default `map-paper`, randomize `true`): `map-paper` = warm map paper with fine ink street lines and soft wash | `watercolour-chart` = transparent watercolour chart washes with delicate ink | `print-relief` = relief-print texture with confident pale ink edges

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- single-focal-point

## Evidence / references
- book-interiors 08/map-fills-spread-everything-orbits
- templates/design/aesthetics surfaces-materials-finishes#surfaces-materials-finishes-contour-lines

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style wordless-town-map-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
