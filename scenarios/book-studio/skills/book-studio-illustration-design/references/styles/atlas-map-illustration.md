# Atlas Map Illustration (`atlas-map-illustration`)

Elegant illustrated map or atlas spread with legible landforms, restrained palette and no baked labels.

Role: `illustration` · medium: `either` · book types: `illustrated-nonfiction`, `exercise-workbook`, `prompt-journal`, `novel`, `picture-book`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-contour-lines` (from `templates/design/aesthetics`)
- `poster-look-fusions#poster-look-fusions-colour-woodblock-prints-c-1760-1860` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Illustrated atlas map for a page about {subject}. A clear, beautiful cartographic view with readable coastlines, rivers, terrain contours, tiny landmark objects and purposeful routes, elegant restrained editorial palette, paper texture and generous empty ocean or margin. {palette} {mood} {surface} Render no place names, labels, compass letters, numbers or text-like marks.
```

Negative: fake place labels, text, compass letters, numbers, cluttered legend, photorealistic satellite, political borders with text, typography, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `parchment-teal-ochre`, randomize `true`): `parchment-teal-ochre` = parchment cream, teal water and ochre land | `slate-sage-cream` = slate water, sage land and cream highlights | `ink-rose-sand` = ink blue, dusty rose and warm sand
- **mood** (default `coastal-journey`, randomize `true`): `coastal-journey` = a coastline, islands and a clear winding journey route | `mountain-basin` = river basins and mountain contours radiating from a quiet centre | `local-watershed` = a compact local landscape with rivers, paths and tiny landmarks
- **surface** (default `atlas-paper`, randomize `true`): `atlas-paper` = warm atlas paper with fine engraved contour lines | `watercolour-chart` = transparent watercolour chart washes with delicate ink | `print-relief` = relief-print texture with confident pale ink edges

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
- templates/design/aesthetics contour-lines

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style atlas-map-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
