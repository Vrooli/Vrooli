# Engraved Classic Cover (`engraved-classic-cover`)

Fine steel-engraving / etching precision with restrained antique palette.

Role: `cover` · medium: `either` · book types: `novel`, `illustrated-nonfiction`, `chapter-book`, `prompt-journal`, `exercise-workbook`, `activity-workbook`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-contour-lines` (from `templates/design/aesthetics`)
- `poster-look-fusions#poster-look-fusions-old-masters-oil-c-1400-1700` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Classical engraved illustration for a book about {subject}. Fine steel engraving and etching, precise crosshatching and stipple, restrained sepia/ink palette on antique paper, elegant central vignette or architectural/cabinet-of-curiosities framing, luxurious classic print feel. {palette} {composition} {surface} Reserve an uncluttered calm open area with calm paper; no lettering or text-like ornaments.
```

Cover instruction: Use intricate craftsmanship as texture, not clutter: one main engraved subject, a symmetric or balanced frame, and a calm open area. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: photo, 3d render, neon, flat vector clipart, random clutter, dense detail behind title field, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "plinth",
    "title_zone": "top",
    "title_scale": 0.84,
    "title_weight": 600,
    "title_tracking": "-0.01em",
    "title_line_height": 0.98,
    "title_case": "none",
    "subtitle_style": "serif-italic",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": [
    "paper-grain",
    "warm-paper"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `sepia-ink`, randomize `true`): `sepia-ink` = warm sepia ink on antique ivory paper | `blue-black` = blue-black ink on cool bone paper | `oxblood-gold` = oxblood ink with muted antique gold on cream
- **composition** (default `central-vignette`, randomize `true`): `central-vignette` = one detailed central vignette surrounded by generous paper | `architectural-frame` = a fine architectural or botanical frame with a central quiet field | `emblem-medallion` = a circular engraved medallion with open paper for a calm open area
- **surface** (default `antique-paper`, randomize `true`): `antique-paper` = aged laid paper with subtle foxing and soft edge tone | `clean-engraving` = clean archival plate impression with minimal aging | `deep-ink` = rich embossed ink bite with strong hatch contrast

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- engraving-detail-discipline
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 surfaces#contour-lines
- book-interiors 01/cover-title-is-art
- design-intelligence L14 cover contrast

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style engraved-classic-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
