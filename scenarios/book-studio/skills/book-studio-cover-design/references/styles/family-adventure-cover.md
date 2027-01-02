# Family Adventure Cover (`family-adventure-cover`)

Warm middle-grade adventure cover with a determined young figure in motion, sweeping landscape and inviting wonder.

Role: `cover` · medium: `raster` · book types: `chapter-book`, `early-reader`, `picture-book` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `mood-print-looks#mood-print-looks-risograph` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-impressionist-painting` (from `templates/design/aesthetics`)
- `poster-look-fusions#poster-look-fusions-colour-woodblock-prints-c-1760-1860` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a family adventure story about {subject}. Expressive illustrated adventure scene with one brave young figure in motion inside a sweeping landscape or journey, a sense of wonder and forward movement, warm approachable warm painted illustration with refined colour and clear shapes. {palette} {composition} {surface} Leave a calm upper area for calm open space and keep one focal figure; no letters, symbols, signs or lettering.
```

Cover instruction: Middle-grade / family adventure energy: one clear heroine or hero seen from behind or in three-quarter view, strong motion and landscape depth, uncluttered sky or top field for calm area, thumbnail-readable silhouette. Avoid scary imagery, text, maps with labels, or cluttered cast. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: horror, realistic gore, dense crowd, readable signs, fake map labels, plastic 3d, stock photo, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "archivo",
    "body_font": "andika",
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

- **palette** (default `teal-amber-sun`, randomize `true`): `teal-amber-sun` = deep teal, golden amber and warm sunlit cream | `plum-apricot-dusk` = plum, apricot and soft dusk lavender | `pine-saffron-sky` = pine green, saffron and open blue sky
- **composition** (default `figure-on-rise`, randomize `true`): `figure-on-rise` = one small figure climbing or stepping forward on a rise with a wide open upper field | `journey-path` = a winding path leads one figure from lower corner toward a distant horizon | `close-wonder` = one figure in close three-quarter view looking toward something bright and distant
- **surface** (default `storybook-gouache`, randomize `true`): `storybook-gouache` = luminous gouache with visible brushwork and paper texture | `print-texture` = warm spot-colour print texture with soft ink edges | `digital-ink-wash` = confident ink line and transparent watercolour wash

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- single-focal-point
- no-lettering-in-art
- character-consistency

## Evidence / references
- book-interiors 09/chapter-book-cover
- book-interiors 08/hero-image-budget
- design-intelligence L14 calm-zone cover design

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style family-adventure-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
