# Pulp Adventure Cover (`pulp-adventure-cover`)

Vintage pulpy poster energy: bold diagonal action, 3-colour print and halftone.

Role: `cover` · medium: `raster` · book types: `novel`, `chapter-book`, `illustrated-nonfiction`, `comic-graphic-novel`, `manga` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `reference-seeds#reference-seeds-1950s-fortune-covers` (from `templates/design/aesthetics`)
- `poster-look-fusions#poster-look-fusions-19th-century-display-type-c-1810-1890` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-halftone` (from `templates/design/aesthetics`)

## Prompt template

```text
Vintage pulp adventure illustration for a story about {subject}. Dramatic graphic composition with bold diagonal movement, limited three-colour print palette, hand-painted pulp illustration energy, halftone and newsprint grain, one heroic focal scene, strong light/shadow shapes and generous calm open areas. {palette} {composition} {surface} No lettering, badges, prices or text-like marks.
```

Cover instruction: Prioritize dramatic staging and a strong central silhouette; keep a calm top or bottom band for open calm space rather than painting words in. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: modern movie poster photorealistic collage, glossy 3d, excessive tiny detail, neon cyberpunk, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "band",
    "title_zone": "top",
    "title_scale": 0.8,
    "title_weight": 700,
    "title_tracking": "-0.01em",
    "title_line_height": 0.97,
    "title_case": "uppercase",
    "subtitle_style": "serif-italic",
    "author_style": "byline",
    "accent_rule": false
  },
  "image_effects": [
    "paper-grain"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `teal-orange-pulp`, randomize `true`): `teal-orange-pulp` = deep teal, burnt orange and cream paper | `crimson-ochre` = crimson, ochre yellow and black | `violet-lime` = violet, acid lime and warm cream
- **composition** (default `diagonal-action`, randomize `true`): `diagonal-action` = a bold diagonal action scene with a large calm band above | `towering-landscape` = a towering landscape/object with a small figure for scale | `mystery-figure` = a mysterious silhouette or vehicle in a dramatic light field
- **surface** (default `newsprint-pulp`, randomize `true`): `newsprint-pulp` = yellowed newsprint grain and faded ink | `halftone-poster` = bold halftone dots and limited-ink print texture | `painted-pulp` = loose painted pulp gouache with paper grain

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- title-contrast-on-art
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 reference-seeds#1950s-Fortune-covers
- book-interiors 01/cover-title-is-art
- design-intelligence L14 cover contrast

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style pulp-adventure-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
