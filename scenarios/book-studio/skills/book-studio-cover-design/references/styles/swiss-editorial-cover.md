# Swiss Editorial Cover (`swiss-editorial-cover`)

Type-led grid discipline, restrained colour and one precise image or mark.

Role: `cover` · medium: `either` · book types: `novel`, `illustrated-nonfiction`, `activity-workbook`, `exercise-workbook`, `chapter-book`, `prompt-journal`, `comic-graphic-novel`, `webtoon`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `historic-movements#historic-movements-swiss-international-typographic-style-1945-1985` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#neo-swiss` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-blueprint-grid` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a book about {subject}. Swiss International Typographic Style graphic discipline: strict asymmetric grid, one precise geometric or photographic motif, restrained paper ground, strong red/black or blue/cream accent, generous white space, crisp edges and subtle offset-print texture. {palette} {composition} {surface} Keep a clean empty calm field for open calm space; do not render any letters or numbers.
```

Cover instruction: Design the art as one disciplined composition with a clear calm open area that can carry large live type; keep only one accent gesture and no decorative noise. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: ornamental flourish, vintage texture overload, multiple competing images, gradients, 3d render, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "archivo",
    "body_font": "archivo",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.78,
    "title_weight": 700,
    "title_tracking": "-0.04em",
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

- **palette** (default `red-black-cream`, randomize `true`): `red-black-cream` = signal red, near-black and warm paper white | `blue-cream-black` = cobalt blue, cream paper and black | `green-white-black` = deep green, off-white and black
- **composition** (default `single-motif`, randomize `true`): `single-motif` = one precise motif isolated in the lower or right grid field | `horizon-band` = a narrow photographic or geometric band across a mostly empty field | `grid-poster` = a structured grid of a few simple shapes with one dominant element
- **surface** (default `offset-paper`, randomize `true`): `offset-paper` = gentle offset print grain and ink-absorbed paper edge | `clean-vector` = crisp clean vector print with minimal texture | `halftone-print` = subtle coarse halftone texture on paper

## Routes

- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- live-type-field-clear
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 poster-looks-tested-recipes#neo-swiss
- book-interiors 01/cover-title-is-art
- design-intelligence L14 cover calm-zone

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style swiss-editorial-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
