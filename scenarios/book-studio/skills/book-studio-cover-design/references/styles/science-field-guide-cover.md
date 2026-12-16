# Science Field-Guide Cover (`science-field-guide-cover`)

Modern illustrated field-guide cover: one clearly observed specimen or natural system with crisp scientific confidence and open title space.

Role: `cover` · medium: `raster` · book types: `illustrated-nonfiction`, `chapter-book`, `exercise-workbook`, `novel`, `prompt-journal`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)
- `poster-look-fusions#poster-look-fusions-colour-woodblock-prints-c-1760-1860` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a science field guide about {subject}. One exquisitely observed central specimen or natural system with accurate scientific detail and quiet editorial clarity, layered like a museum plate but contemporary, generous paper margin and a calm open area. {palette} {composition} {surface} Leave one clean low-detail calm open area and one strong focal subject; no typography, labels, numbers or letter-like symbols.
```

Cover instruction: Design like a contemporary science/nature field guide: single specimen or system, crisp detail at the focal point, calm paper field for calm open space and subtitle, strong silhouette at 100 px tall. No fake labels, arrows, captions or specimen tags with lettering. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: messy scrapbook, multiple competing specimens, fake labels, tiny text, neon colour, plastic 3d render, stock photo collage, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.88,
    "title_weight": 700,
    "title_tracking": "-0.015em",
    "title_line_height": 0.97,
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

- **palette** (default `mineral-teal-cream`, randomize `true`): `mineral-teal-cream` = mineral teal, slate ink and warm cream paper | `moss-ochre-ivory` = moss green, ochre and soft ivory | `indigo-coral-paper` = deep indigo, coral accent and pale paper
- **composition** (default `specimen-offset`, randomize `true`): `specimen-offset` = one observant specimen placed toward the lower right with a wide clean field above left | `system-arc` = a small connected natural system arcing gently around an open upper calm open area | `single-plate` = one centered vertical plate with a disciplined margin of untouched paper
- **surface** (default `matte-plate`, randomize `true`): `matte-plate` = matte museum plate paper with fine grain and subtle ink depth | `risograph-grain` = delicate risograph grain with two-colour overprint | `cut-paper-depth` = soft layered cut-paper shadows with clean edges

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
- book-interiors 08/three-weights-of-illustration
- design-intelligence L12 poster-looks-tested-recipes#botanical
- design-intelligence L14 calm-zone cover design

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style science-field-guide-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
