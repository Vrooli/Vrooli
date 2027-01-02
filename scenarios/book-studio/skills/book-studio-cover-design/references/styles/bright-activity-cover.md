# Bright Activity Cover (`bright-activity-cover`)

Playful activity-book cover with a bold friendly object cluster, crisp shapes and energetic optimism for children and families.

Role: `cover` · medium: `either` · book types: `activity-workbook`, `early-reader`, `picture-book`, `board-book`, `exercise-workbook`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `historic-movements#historic-movements-bauhaus-1919-1933` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#supergraphics` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a playful activity composition about {subject}. Bright, friendly illustrated object cluster: a small cast of simple playful shapes, toys, craft tools or creatures arranged with crisp confident silhouettes, cheerful limited palette, subtle paper grain and joyful movement. {palette} {composition} {surface} Leave a clean generous calm open area; no words, numbers, letters or game instructions in the art.
```

Cover instruction: Playful activity-book appeal: a small coherent cluster of 3-6 simple objects/creatures with strong silhouette and happy rhythm, uncluttered upper or side calm open area, flat confident colour, crisp at thumbnail size. Avoid dense where's-Wally patterns, licensed characters, or fake text. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: cluttered hidden-object maze, tiny detail, licensed character, fake lettering, busy pattern, plastic 3d, photographic stock, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "archivo",
    "body_font": "andika",
    "title_layout": "plinth",
    "title_zone": "top",
    "title_scale": 0.85,
    "title_weight": 700,
    "title_tracking": "-0.03em",
    "title_line_height": 0.94,
    "title_case": "none",
    "subtitle_style": "sans",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": []
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `sunny-coral-teal`, randomize `true`): `sunny-coral-teal` = sunny yellow, coral red and teal on warm white | `lilac-lime-cream` = soft lilac, fresh lime and cream | `sky-tangerine-navy` = sky blue, tangerine and deep navy accents
- **composition** (default `cluster-low`, randomize `true`): `cluster-low` = a friendly cluster of objects anchored low with a broad open calm open area above | `playful-arc` = objects bounce in a loose arc around a clean center-left calm open area | `stacked-balance` = a playful balanced stack of objects on one side with open space opposite
- **surface** (default `bright-paper`, randomize `true`): `bright-paper` = crisp bright paper with subtle screenprint grain | `cut-felt` = soft cut-felt and paper shapes with gentle shadow | `painted-flat` = clean gouache-flat shapes with hand-painted edges

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- single-focal-point
- no-lettering-in-art
- title-contrast-on-art

## Evidence / references
- book-interiors 06/page-type-ratio
- design-intelligence L12 poster-looks-tested-recipes#supergraphics
- design-intelligence L14 calm-zone cover design

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style bright-activity-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
