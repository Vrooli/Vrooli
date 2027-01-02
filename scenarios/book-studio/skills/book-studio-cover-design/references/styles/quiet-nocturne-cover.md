# Quiet Nocturne Cover (`quiet-nocturne-cover`)

Atmospheric blue-hour scene with one lit window or lamp, deep quiet shadows and a clear title field.

Role: `cover` · medium: `raster` · book types: `novel`, `illustrated-nonfiction`, `chapter-book`, `prompt-journal`, `picture-book` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-looks-tested-recipes#soft-focus-screened` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only blue-hour scene for a book about {subject}. One quiet lit window, lamp or path in a deep blue evening landscape, soft atmospheric depth, quiet shadows and a clear open sky or wall for live type. {palette} {composition} {surface} Render no lettering, signs with words, labels or numbers.
```

Cover instruction: Keep the scene still and cinematic: one point of warm light in a deep blue field, plenty of calm space for live type, strong readable silhouette at thumbnail size. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: busy street, many lights, harsh neon, daylight, plastic 3d render, stock photo collage, typography, letters, numbers, logo, watermark, signature, border, words, title text

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.88,
    "title_weight": 600,
    "title_tracking": "0em",
    "title_line_height": 1,
    "title_case": "none",
    "subtitle_style": "serif-italic",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": [
    "vintage-film"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `blue-hour-amber`, randomize `true`): `blue-hour-amber` = deep blue-hour dusk, soft violet shadow and one warm amber light | `slate-rose-cream` = slate blue night, dusty rose horizon and pale cream light | `teal-indigo-gold` = dark teal, indigo and a single soft gold light
- **composition** (default `window-low`, randomize `true`): `window-low` = one small lit window or lamp low in the frame beneath a wide quiet sky | `path-distance` = one soft lit path or road leading into the distance with open shadow above | `shore-horizon` = one quiet horizon with a single light near the edge and a large calm sky
- **surface** (default `soft-film`, randomize `true`): `soft-film` = soft atmospheric photograph with gentle film grain and muted colour | `painterly-night` = quiet matte painting with soft brushed edges | `cool-wash` = cool watercolour dusk wash with restrained ink

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- live-type-field-clear
- quiet-zone-contrast
- no-lettering-in-art

## Evidence / references
- templates/design/aesthetics poster-looks-tested-recipes#soft-focus-screened
- book-interiors 08/hero-image-budget

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style quiet-nocturne-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
