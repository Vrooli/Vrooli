# Architectural Drawing Cover (`architectural-drawing-cover`)

Precise architectural ink-and-wash cover built from a sectional drawing of one place, with measured linework and open paper for live type.

Role: `cover` · medium: `either` · book types: `illustrated-nonfiction`, `chapter-book`, `exercise-workbook`, `activity-workbook`, `prompt-journal`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-blueprint-grid` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-contour-lines` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only architectural illustration for a book about {subject}. A precise ink-and-wash sectional drawing of one place or structure, fine technical linework, restrained watercolour washes, clear layered depth and generous open paper. {palette} {composition} {surface} Render no labels, letters, numbers, arrows with text or title marks.
```

Cover instruction: Make the drawing feel measured, calm and legible at thumbnail size: one clear structure or street section, disciplined line hierarchy, open paper field for live type. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: messy sketch, many competing buildings, fake labels, tiny text, neon colour, plastic 3d render, stock photo collage, typography, letters, numbers, logo, watermark, signature, border, words, title text

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "archivo",
    "title_layout": "band",
    "title_zone": "top",
    "title_scale": 0.86,
    "title_weight": 600,
    "title_tracking": "0em",
    "title_line_height": 1,
    "title_case": "none",
    "subtitle_style": "sans",
    "author_style": "caps",
    "accent_rule": true
  },
  "image_effects": [
    "paper-grain"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `blueprint-ochre-paper`, randomize `true`): `blueprint-ochre-paper` = blueprint blue-grey line and warm ochre wash on cream paper | `ink-sage-terracotta` = sepia ink, muted sage and terracotta on warm paper | `graphite-teal-sand` = graphite line, cool teal wash and pale sand paper
- **composition** (default `corner-section`, randomize `true`): `corner-section` = a single street or building corner in axonometric section in the lower two thirds with open sky above | `long-section` = one long horizontal section across the lower half with a quiet field above | `centered-plate` = one centered architectural plate with a disciplined margin of untouched paper
- **surface** (default `ink-wash-paper`, randomize `true`): `ink-wash-paper` = fine ink line with light transparent watercolour wash on textured paper | `clean-line` = crisp even technical ink line with very pale flat washes | `soft-wash` = loose graphite underdrawing with soft atmospheric wash

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- live-type-field-clear
- quiet-zone-contrast
- no-lettering-in-art

## Evidence / references
- templates/design/aesthetics surfaces-materials-finishes#surfaces-materials-finishes-blueprint-grid
- book-interiors 08/architectural-section-explainer

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style architectural-drawing-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
