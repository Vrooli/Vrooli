# Mystery Thriller Cover (`mystery-thriller-cover`)

Cinematic suspense cover with a single ominous detail, deep atmosphere and a knife-clean title field.

Role: `cover` · medium: `raster` · book types: `novel`, `chapter-book`, `illustrated-nonfiction` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-blurred-photo` (from `templates/design/aesthetics`)
- `futurisms#futurisms-moody-corporate-futurism` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-grainy-gradient` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a mystery or thriller about {subject}. Cinematic suspense composition: one single ominous detail or distant figure in a moody atmospheric landscape or interior, deep shadow and one sliver of cold light, restrained noir palette, filmic grain and a large calm dark field for open calm space. {palette} {light} {surface} No lettering, text, numerals, signs or logo marks.
```

Cover instruction: Thriller artwork restraint: one unsettling detail, a lot of moody negative space for calm open space, strong contrast and thumbnail mystery. No gore, no busy action scene, no stock detective clichés, no readable signs or text. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: gore, horror monster, busy action scene, stock detective silhouette cliché, readable signs, splatter, plastic 3d, typography, letters, numbers, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "archivo",
    "title_layout": "plinth",
    "title_zone": "top",
    "title_scale": 0.8,
    "title_weight": 700,
    "title_tracking": "-0.01em",
    "title_line_height": 0.97,
    "title_case": "none",
    "subtitle_style": "sans",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": [
    "film-grain"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `midnight-steel-amber`, randomize `true`): `midnight-steel-amber` = midnight blue, wet steel grey and one amber light | `charcoal-sage-cold` = charcoal, muted sage and cold window light | `oxblood-fog-cream` = oxblood shadow, fog grey and pale cream
- **light** (default `sliver-of-light`, randomize `true`): `sliver-of-light` = one narrow sliver of cold light cutting through deep shadow | `distant-window` = one distant lit window or doorway in a dark haze | `overcast-glare` = flat overcast glare with a single long dark shadow
- **surface** (default `film-grain`, randomize `true`): `film-grain` = fine cinematic film grain with soft blurred depth | `wet-glass` = rain-beaded wet glass distortion and muted reflection | `matte-noir` = matte noir paper grain with restrained painterly shadow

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
- book-interiors 09/novel-cover
- design-intelligence L12 futurisms#moody-corporate-futurism
- design-intelligence L14 calm-zone cover design

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style mystery-thriller-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
