# Risograph Zine Cover (`risograph-zine-cover`)

Fluorescent-ish spot inks, halftone grain and joyful graphic clarity.

Role: `cover` · medium: `raster` · book types: `picture-book`, `prompt-journal`, `chapter-book`, `illustrated-nonfiction`, `activity-workbook`, `exercise-workbook`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `mood-print-looks#mood-print-looks-risograph` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-halftone` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Risograph zine artwork for a book about {subject}. Two or three spot inks printed with visible misregistration, coarse halftone and paper grain, bold simplified shapes and playful hand-cut character, uncoated paper warmth, strong graphic silhouette. {palette} {composition} {surface} Leave an uncluttered calm open area; render no typography or text-like marks.
```

Cover instruction: Celebrate the two-ink print process and imperfect registration; keep the composition simple and poster-like, with one dominant motif and a clear calm open area. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: smooth digital gradient, glossy 3d render, photorealistic detail, many colours, tiny clutter, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "archivo",
    "body_font": "archivo",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.88,
    "title_weight": 700,
    "title_tracking": "-0.035em",
    "title_line_height": 0.94,
    "title_case": "none",
    "subtitle_style": "sans",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": [
    "paper-grain"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `fluorescent-pink-teal`, randomize `true`): `fluorescent-pink-teal` = fluorescent pink, cobalt teal and warm cream paper | `orange-blue` = riso orange, bright blue and off-white | `green-black-yellow` = grass green, black and riso yellow on cream
- **composition** (default `central-motif`, randomize `true`): `central-motif` = one playful central motif with generous irregular white border | `overlap-cutout` = two or three large overlapping cut-out shapes | `borderless-scene` = a simple flat scene filling most of the artwork with a calm open area
- **surface** (default `misregistered-riso`, randomize `true`): `misregistered-riso` = visible slight misregistration, halftone dots and paper fibre | `clean-riso` = clean two-ink riso with light grain | `heavy-grain` = heavy uncoated paper grain and ink bite

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- no-lettering-in-art
- spot-colour-discipline

## Evidence / references
- design-intelligence L12 mood-print-looks#risograph
- book-interiors 01/cover-title-is-art
- design-intelligence L14 thumbnail legibility

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style risograph-zine-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
