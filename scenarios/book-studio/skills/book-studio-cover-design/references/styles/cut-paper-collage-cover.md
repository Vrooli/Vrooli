# Cut-Paper Collage Cover (`cut-paper-collage-cover`)

Tactile layered torn/cut paper shapes with handmade edges and limited palette.

Role: `cover` · medium: `either` · book types: `picture-book`, `chapter-book`, `prompt-journal`, `illustrated-nonfiction`, `activity-workbook`, `exercise-workbook`, `board-book`, `early-reader`, `manga`, `webtoon`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-looks-tested-recipes#torn-paper-portrait` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-single-hue-landscape` (from `templates/design/aesthetics`)

## Prompt template

```text
Cut-paper collage illustration for a story about {subject}. Layered torn and cut paper shapes with visible fibrous edges, subtle drop shadows, flat limited palette, handmade abstracted figures/objects and bold graphic composition. {palette} {composition} {surface} Reserve a flat quiet paper region for a calm open area; no typography, lettering or text-like scraps.
```

Cover instruction: Build the image from 3-6 large paper shapes with readable silhouette and restrained texture; keep text field flat and calm. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: photograph, 3d render, glossy plastic, overly detailed textures, tiny scraps, many colours, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "andika",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.82,
    "title_weight": 700,
    "title_tracking": "-0.02em",
    "title_line_height": 0.96,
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

- **palette** (default `kraft-midnight`, randomize `true`): `kraft-midnight` = kraft brown, midnight blue, cream and a coral accent | `paper-citrus` = ivory, leaf green, ochre and tangerine | `ink-blush` = charcoal, blush pink, bone and moss green
- **composition** (default `layered-landscape`, randomize `true`): `layered-landscape` = overlapping paper landscape planes with a wide quiet sky | `collage-figure` = one abstracted figure/creature built from cut shapes | `floating-shapes` = a loose constellation of meaningful cut shapes around an open field
- **surface** (default `fibrous-paper`, randomize `true`): `fibrous-paper` = visible torn fibres and soft layered shadows | `smooth-cut` = clean scissor-cut edges with subtle paper grain | `printed-scrap` = recycled printed-paper fragments without readable text

## Routes

- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- no-lettering-in-art
- shape-silhouette-readability

## Evidence / references
- design-intelligence L12 poster-looks-tested-recipes#torn-paper-portrait
- book-interiors 01/cover-title-is-art
- design-intelligence L14 thumbnail legibility

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style cut-paper-collage-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
