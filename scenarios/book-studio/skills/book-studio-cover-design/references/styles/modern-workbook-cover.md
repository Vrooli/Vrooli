# Modern Workbook Cover (`modern-workbook-cover`)

Bright system-led educational cover with one friendly motif, confident colour blocks and an open live-type field.

Role: `cover` · medium: `raster` · book types: `activity-workbook`, `exercise-workbook`, `prompt-journal`, `illustrated-nonfiction`, `chapter-book`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-looks-tested-recipes#neo-swiss` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#supergraphics` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a book about {subject}. Crisp, optimistic educational illustration: one clear hero motif or object study with friendly character, simple confident shapes, disciplined flat colour blocks, subtle paper grain and excellent thumbnail clarity. {palette} {composition} {surface} Keep a generous uncluttered calm open area across the upper third for live type; render no letters, numerals or letter-like marks.
```

Cover instruction: Design for immediate thumbnail recognition: one dominant motif, one accent colour family, generous open space in the calm area. Avoid busy classroom collage or cluttered stationery. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: cluttered classroom collage, tiny illegible detail, stock-photo children, plastic 3d render, gradients, neon rainbow, busy all-over pattern, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "archivo",
    "body_font": "andika",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.9,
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

- **palette** (default `marigold-navy-cream`, randomize `true`): `marigold-navy-cream` = marigold yellow, deep navy and warm cream | `teal-coral-paper` = teal, coral red and soft paper white | `violet-ochre-mist` = violet, ochre and pale mist grey
- **composition** (default `single-hero-field`, randomize `true`): `single-hero-field` = one large icon-like motif anchored in the lower two thirds with a clean calm open area above | `editorial-band` = a horizontal band of a few simple objects across the lower half and open calm space above | `bold-arc` = a bold simple arch or circle framing one small motif and generous empty space
- **surface** (default `screenprint-paper`, randomize `true`): `screenprint-paper` = clean screen-print colour blocks with subtle uncoated paper texture | `risograph-grain` = slightly grainy risograph ink with soft misregistration | `cut-paper-flat` = matte cut-paper shapes with crisp edges and soft micro-shadow

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- live-type-field-clear
- single-focal-point
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 poster-looks-tested-recipes#neo-swiss
- book-interiors 06/workbook-cover
- design-intelligence L14 cover calm-zone

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style modern-workbook-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
