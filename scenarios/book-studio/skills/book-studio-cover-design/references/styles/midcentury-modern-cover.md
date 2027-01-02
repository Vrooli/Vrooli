# Mid-Century Modern Cover (`midcentury-modern-cover`)

Cut-paper geometric shapes, flat spot colours and confident negative space.

Role: `cover` · medium: `either` · book types: `picture-book`, `chapter-book`, `illustrated-nonfiction`, `novel`, `activity-workbook`, `exercise-workbook`, `prompt-journal`, `board-book`, `early-reader`, `comic-graphic-novel`, `webtoon`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `historic-movements#historic-movements-googie-mid-century-kitsch-1940-1960` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#line-and-spectrum` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a book about {subject}. Mid-century modern artwork, layered cut-paper geometric forms, simplified representational silhouette, limited spot-colour palette, generous flat colour and intentional negative space, subtle print grain and slight ink registration offset. {palette} {composition} {surface} Keep the calm open area flat and calm; no typography or symbols resembling letters.
```

Cover instruction: Use strong shape hierarchy and one or two recognizable motifs; keep shapes clear of the trim and calm open area; the artwork must read as a confident poster at thumbnail size. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: photograph, 3d render, glossy gradient, complex texture, clutter, small figures, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "archivo",
    "body_font": "archivo",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.82,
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

- **palette** (default `mustard-slate`, randomize `true`): `mustard-slate` = mustard yellow, deep slate blue, warm cream and a burnt-orange accent | `teal-ochre` = teal, ochre, charcoal and ivory | `olive-coral` = olive green, coral red, bone white and near-black
- **composition** (default `diagonal-motif`, randomize `true`): `diagonal-motif` = one bold diagonal motif crossing a calm flat field | `stacked-shapes` = stacked geometric landscape with a large quiet upper field | `emblem` = centered emblem-like motif with generous surrounding space
- **surface** (default `screenprint`, randomize `true`): `screenprint` = subtle screenprint paper grain and slight ink misregistration | `flat-print` = clean flat spot-colour print with minimal grain | `risograph-paper` = soft risograph texture on uncoated stock

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- shape-silhouette-readability
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 poster-looks-tested-recipes#line-and-spectrum
- book-interiors 01/book-form-families
- design-intelligence L14 cover hierarchy

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style midcentury-modern-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
