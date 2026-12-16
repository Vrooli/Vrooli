# Paper-Cut Collage Illustration (`paper-cut-collage-illustration`)

Layered cut/torn paper shapes with handmade edges and graphic simplicity.

Role: `illustration` · medium: `either` · book types: `picture-book`, `chapter-book`, `prompt-journal`, `illustrated-nonfiction`, `activity-workbook` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `poster-looks-tested-recipes#torn-paper-portrait` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior collage illustration of {subject}. Layered torn and cut paper shapes, fibrous edges, flat limited palette, subtle paper shadows and simplified graphic forms with handmade warmth. {palette} {layering} {surface} Keep the requested text/quiet zone as flat pale paper; no lettering, text fragments or borders.
```

Negative: photograph, 3d render, glossy plastic, tiny scraps, many colours, busy detail behind text zone, typography, letters, numbers, watermark, signature

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `kraft-midnight`, randomize `true`): `kraft-midnight` = kraft, midnight blue, cream and coral accent | `leaf-ochre` = olive, ochre, bone white and charcoal | `blush-moss` = dusty pink, moss green, ivory and soft brown
- **layering** (default `layered-landscape`, randomize `true`): `layered-landscape` = overlapping landscape planes with clear depth | `cut-figure` = one simplified figure/object built from overlapping cut shapes | `constellation` = a small cluster of meaningful symbolic shapes with open space
- **surface** (default `fibrous-paper`, randomize `true`): `fibrous-paper` = visible torn paper fibres and soft shadows | `smooth-cut` = clean scissor-cut edges with subtle grain | `printed-scrap` = recycled printed paper texture with no readable text

## Routes

- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- shape-silhouette-readability
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 poster-looks-tested-recipes#torn-paper-portrait
- book-interiors 01/picture-book-spreads

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style paper-cut-collage-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
