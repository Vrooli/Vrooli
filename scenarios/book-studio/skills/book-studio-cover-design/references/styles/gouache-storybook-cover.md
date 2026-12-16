# Gouache Storybook Cover (`gouache-storybook-cover`)

Luminous painted children's book cover with tactile pigment and one clear character/object.

Role: `cover` · medium: `raster` · book types: `picture-book`, `board-book`, `early-reader`, `chapter-book`, `activity-workbook`, `illustrated-nonfiction` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-look-fusions#poster-look-fusions-old-masters-oil-c-1400-1700` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-impressionist-painting` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Children's picture-book painting for a story about {subject}. Luminous gouache and colored-pencil illustration on textured paper, warm restrained palette, tactile pigment edges, loose confident brushwork, one clear focal character or object with a memorable silhouette, atmospheric depth and a calm pale wash area for a calm open area. {palette} {composition} {surface} No lettering or text in the image.
```

Cover instruction: Make the single character/object irresistible at thumbnail size; keep the calm open area calm and simple (sky, wall or soft wash), with no small busy detail under it. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: generic clipart, plastic 3d, stock-vector look, oversaturated primary colours, clutter, busy all-over detail, tiny figures, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "andika",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.8,
    "title_weight": 700,
    "title_tracking": "-0.02em",
    "title_line_height": 0.96,
    "title_case": "none",
    "subtitle_style": "serif-italic",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": [
    "paper-grain"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `warm-sunset`, randomize `true`): `warm-sunset` = sun-warmed ochre, dusty rose, sage and cream | `twilight-blue` = deep twilight blue, milk-white moon, soft gold and teal | `fresh-garden` = leaf green, butter yellow, terracotta and warm white
- **composition** (default `close-character`, randomize `true`): `close-character` = one close character or object against a calm colour wash | `wide-landscape` = a small figure in a wide atmospheric landscape with open sky for a calm open area | `interior-window` = a warm interior window scene with a quiet upper field
- **surface** (default `tactile-gouache`, randomize `true`): `tactile-gouache` = visible gouache brushstrokes and watercolor paper tooth | `soft-pastel` = soft colored-pencil crosshatching and creamy gouache | `print-textured` = gentle printmaking texture with grainy pigment edges

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- single-focal-point
- title-contrast-on-art
- no-lettering-in-art

## Evidence / references
- book-interiors 01/text-zone-table
- book-interiors 02/book-dash-type-table
- design-intelligence L14 cover title legibility

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style gouache-storybook-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
