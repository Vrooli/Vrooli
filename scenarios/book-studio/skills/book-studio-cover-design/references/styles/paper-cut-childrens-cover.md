# Paper-Cut Children's Cover (`paper-cut-childrens-cover`)

Friendly uncluttered picture-book cover with one charming character and soft handmade shapes.

Role: `cover` · medium: `either` · book types: `picture-book`, `board-book`, `early-reader`, `activity-workbook` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `mood-print-looks#mood-print-looks-cottagecore-named-2018-surged-2020` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-grass-cloud-sky` (from `templates/design/aesthetics`)

## Prompt template

```text
Children's picture-book illustration for a gentle story about {subject}. One clear charming character or object with a simple expressive silhouette, soft handmade cut-paper/gouache shapes, rounded friendly forms, warm harmonious palette, ample breathing room and a calm simple wash/sky area for a calm open area. {palette} {composition} {surface} No lettering, text or decorative badge; keep the composition simple enough for a 4-year-old to recognise at a glance.
```

Cover instruction: Favour one big lovable subject and very few supporting elements; calm area must be plain and quiet, not detailed foliage or texture. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: busy scene, many small characters, scary detail, hyperrealistic texture, plastic 3d, saturated primary rainbow, cluttered border, typography, letters, numbers, logo, watermark, signature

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

- **palette** (default `meadow-warm`, randomize `true`): `meadow-warm` = meadow green, butter yellow, soft coral and cream | `night-lullaby` = soft midnight blue, pale moon, amber and lilac | `seaside-soft` = seafoam, sand, pale sky blue and warm white
- **composition** (default `hero-character`, randomize `true`): `hero-character` = one large expressive character centered low with open sky above | `small-world` = a tiny simple world scene with one clear hero and big quiet sky | `object-story` = one oversized meaningful object with a small accompanying character
- **surface** (default `soft-handmade`, randomize `true`): `soft-handmade` = soft hand-cut/gouache texture with delicate paper grain | `clean-storybook` = clean warm storybook painting with subtle texture | `felt-paper` = felt-like soft paper shapes with gentle shadows

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- single-focal-point
- no-lettering-in-art
- age-appropriate-simplicity

## Evidence / references
- book-interiors 01/twelve-spread-recipe
- book-interiors 02/words-per-spread-age-2-5
- design-intelligence L14 cover title legibility

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style paper-cut-childrens-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
