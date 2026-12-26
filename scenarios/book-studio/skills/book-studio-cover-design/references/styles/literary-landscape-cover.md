# Literary Landscape Cover (`literary-landscape-cover`)

Contemporary literary fiction cover with an atmospheric landscape, a small human presence and painterly restraint.

Role: `cover` · medium: `raster` · book types: `novel`, `chapter-book`, `illustrated-nonfiction` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-look-fusions#poster-look-fusions-old-masters-oil-c-1400-1700` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-single-hue-landscape` (from `templates/design/aesthetics`)
- `mood-print-looks#mood-print-looks-cottagecore-named-2018-surged-2020` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a about {subject}. Atmospheric landscape painting: a wide quiet land or waterscape with one small human presence, painterly light and weather, restrained sophisticated colour, a calm simplified sky or water field for open calm space. {palette} {mood} {surface} No lettering, text, numerals, signage or logo marks.
```

Cover instruction: Design for a literary scene: one expansive atmospheric scene, small human scale, generous quiet sky/water for calm open space, strong mood at thumbnail size. Avoid faces, crowds, buildings with signs, fantasy effects or photo stock. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: busy city street, readable signs, fantasy castle, crowded figures, oversaturated sunset, plastic 3d, stock photo collage, typography, letters, numbers, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.68,
    "title_weight": 600,
    "title_tracking": "-0.01em",
    "title_line_height": 0.96,
    "title_case": "none",
    "subtitle_style": "serif-italic",
    "author_style": "byline",
    "accent_rule": true,
    "title_align": "right"
  },
  "image_effects": [
    "vintage-film",
    "soft-vignette"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `slate-dusk-ochre`, randomize `true`): `slate-dusk-ochre` = slate blue, dusk rose and faded ochre | `emerald-mist-cream` = emerald grey, soft mist and warm cream | `umber-sky-ivory` = umber, pale winter sky and ivory light
- **mood** (default `quiet-before-weather`, randomize `true`): `quiet-before-weather` = quiet suspended moment before weather changes, soft luminous air | `late-summer-memory` = late-summer evening warmth with a gentle nostalgic haze | `winter-distance` = clear cold distance with restrained frosted light
- **surface** (default `thin-oil`, randomize `true`): `thin-oil` = thin oil glazes with visible linen texture | `gouache-matte` = matte gouache with soft brush edges and paper grain | `soft-pastel` = velvety pastel haze with delicate granular texture

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- single-focal-point
- no-lettering-in-art
- title-contrast-on-art

## Evidence / references
- book-interiors 09/novel-cover
- design-intelligence L12 poster-look-fusions#old-masters
- design-intelligence L14 calm-zone cover design

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style literary-landscape-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
