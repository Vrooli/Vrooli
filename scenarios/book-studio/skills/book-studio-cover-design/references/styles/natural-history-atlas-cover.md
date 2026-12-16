# Natural History Atlas Cover (`natural-history-atlas-cover`)

Modern museum-atlas cover combining a richly observed specimen or terrain plate with cartographic order.

Role: `cover` · medium: `raster` · book types: `illustrated-nonfiction`, `chapter-book`, `picture-book`, `prompt-journal`, `novel`, `activity-workbook` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)
- `style-fusions#style-fusions-vintage-type-botanical-prints` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-contour-lines` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a book about {subject}. Modern natural-history atlas plate: one richly observed specimen, landscape or map fragment painted with museum-plate precision, fine contour and contour-line cartography, layered translucent washes, restrained scientific colour and elegant negative space. {palette} {composition} {surface} Keep a clean calm field and a single clear focal subject; no letters, labels or numerals.
```

Cover instruction: Compose like a contemporary museum atlas plate: one large focal specimen/landscape fully inside the trim, fine secondary contour lines, generous calm paper field for open calm space. Avoid crowded field-guide grids. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: cluttered field-guide grid, tiny unreadable labels, modern clipart, plastic 3d render, neon colour, dense all-over pattern, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.86,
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

- **palette** (default `indigo-ochre-bone`, randomize `true`): `indigo-ochre-bone` = indigo ink, ochre and warm bone paper | `moss-copper-cream` = deep moss green, copper and cream | `slate-sepia-sky` = slate blue, sepia and pale sky
- **composition** (default `specimen-hero`, randomize `true`): `specimen-hero` = one large specimen or terrain study anchored low with calm paper above | `contour-island` = a small topographic island or landscape study surrounded by fine contour rings | `archival-vignette` = a compact archival plate vignette with generous empty margins and fine leader-line geometry
- **surface** (default `layered-wash`, randomize `true`): `layered-wash` = layered transparent watercolour washes over fine ink | `lithograph-grain` = fine lithograph grain and soft chalk tone | `clean-museum-plate` = clean museum-plate paper with crisp ink and minimal texture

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
- design-intelligence L14 cover craft
- book-interiors 08/illustrated-nonfiction-cover
- design-intelligence L12 poster-looks-tested-recipes#botanical

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style natural-history-atlas-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
