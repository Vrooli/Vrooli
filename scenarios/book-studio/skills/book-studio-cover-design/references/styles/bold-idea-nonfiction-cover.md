# Bold Idea Nonfiction Cover (`bold-idea-nonfiction-cover`)

Big-idea nonfiction cover built around one surprising conceptual still life or sculptural object with confident colour and open space for type.

Role: `cover` · medium: `raster` · book types: `illustrated-nonfiction`, `exercise-workbook`, `activity-workbook`, `chapter-book`, `novel`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `historic-movements#historic-movements-swiss-international-typographic-style-1945-1985` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-blueprint-grid` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a big-idea nonfiction book about {subject}. One surprising, sculptural conceptual object or still life that makes the idea instantly visible, photographed with soft studio authority or painted with crisp editorial clarity, single idea and strong silhouette, generous uncluttered field for a large calm open space. {palette} {composition} {surface} Render no words, letters, numerals, diagrams with text, or logo-like marks.
```

Cover instruction: Make the idea legible in one glance: one bold object/metaphor, uncluttered composition, strong contrast where live type will sit, no montage of many small ideas, no stock business clichés, no fake lettering. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: busy infographic, many small objects, handshake cliché, laptop stock photo, fake diagram text, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "archivo",
    "body_font": "literata",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.86,
    "title_weight": 700,
    "title_tracking": "-0.04em",
    "title_line_height": 0.93,
    "title_case": "none",
    "subtitle_style": "sans",
    "author_style": "byline",
    "accent_rule": false
  },
  "image_effects": []
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `cobalt-tomato-cream`, randomize `true`): `cobalt-tomato-cream` = cobalt blue, tomato red and warm cream | `forest-amber-chalk` = deep forest, warm amber and chalk white | `black-lime-paper` = clean black, acidic lime and paper neutral
- **composition** (default `odd-object-low`, randomize `true`): `odd-object-low` = one bold conceptual object anchored in the lower half with a large calm open area above | `floating-isolate` = one luminous object floating in the upper right with clean space along the left | `table-arrangement` = a precise tabletop still life of two or three objects with a quiet field above
- **surface** (default `studio-matte`, randomize `true`): `studio-matte` = soft studio light on matte paper with gentle shadow | `halftone-editorial` = crisp editorial halftone with restrained overprint | `cut-object` = layered paper-cut object with tactile depth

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
- book-interiors 08/hero-image-budget
- design-intelligence L12 poster-looks-tested-recipes#neo-swiss
- design-intelligence L14 calm-zone cover design

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style bold-idea-nonfiction-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
