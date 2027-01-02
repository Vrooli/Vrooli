# Paper Essay Cover (`paper-essay-cover`)

Minimal literary essay or poetry cover built from layered paper shapes, one quiet motif and generous open space.

Role: `cover` · medium: `either` · book types: `novel`, `prompt-journal`, `chapter-book`, `illustrated-nonfiction` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `historic-movements#historic-movements-minimalism` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-water-ripples` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a essay or poetry collection about {subject}. Minimal layered paper composition: one quiet abstract motif made from torn, cut and folded paper with delicate shadow and tactile fibre, generous empty field and restrained two-tone palette. {palette} {composition} {surface} Keep a large calm field for open calm space; no lettering, text, numerals, stamps or logos.
```

Cover instruction: Quiet minimalism: one small paper motif or abstract horizon, 60-75% calm negative space for calm open space/author, tactile material depth, strong thumbnail silhouette. No busy pattern, no collage of many pieces, no handwriting. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: busy collage, many shapes, glitter, 3d mockup, gradient mesh, photo-edit, typography, letters, numbers, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.86,
    "title_weight": 600,
    "title_tracking": "-0.01em",
    "title_line_height": 0.98,
    "title_case": "none",
    "subtitle_style": "serif-italic",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": []
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `bone-ink-rust`, randomize `true`): `bone-ink-rust` = bone paper, soft charcoal ink and one rust accent | `sage-cream-ochre` = pale sage, cream and muted ochre | `dusty-blue-chalk` = dusty blue, chalk white and a narrow coral edge
- **composition** (default `low-quiet-motif`, randomize `true`): `low-quiet-motif` = one small paper motif set low with a large empty field above | `rule-and-fold` = one long folded paper horizon and a tiny accent object below | `off-center-oval` = one off-center cut-paper oval or arch with delicate shadow
- **surface** (default `cotton-paper`, randomize `true`): `cotton-paper` = soft cotton rag paper with visible fibre and tooth | `deckle-layers` = deckle-edged layered paper with soft cast shadow | `printed-grain` = subtle letterpress grain with slight ink bite

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- single-focal-point
- no-lettering-in-art
- title-contrast-on-art

## Evidence / references
- book-interiors 09/novel-cover
- design-intelligence L12 historic-movements#minimalism
- design-intelligence L14 calm-zone cover design

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style paper-essay-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
