# Literary Clothbound Cover (`literary-clothbound-cover`)

Tactile clothbound-classic cover with a woven ground and one embossed emblem or landscape vignette.

Role: `cover` · medium: `raster` · book types: `novel`, `chapter-book`, `illustrated-nonfiction`, `prompt-journal` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-felt` (from `templates/design/aesthetics`)
- `mood-print-looks#mood-print-looks-dark-academia-tiktok-early-2020s` (from `templates/design/aesthetics`)
- `poster-look-fusions#poster-look-fusions-old-masters-oil-c-1400-1700` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a book about {subject}. Clothbound artwork: tactile woven cloth ground in a deep quiet colour, one small blind-embossed or foil-toned emblem, landscape vignette or botanical motif placed with classical restraint, paper fibre and subtle wear, generous uncluttered calm open area. {palette} {composition} {surface} Render no letters, numerals, borders or text-like marks.
```

Cover instruction: Design for a premium clothbound or essay collection: tactile woven ground, one centered or low emblem with generous negative space for calm open space/author type in foil or ink. No busy photographic scenes. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: photographic scene, glossy 3d mockup, multiple competing motifs, neon colour, busy pattern, ornaments covering title field, typography, letters, numbers, logo, watermark, signature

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
    "title_tracking": "-0.005em",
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

- **palette** (default `oxblood-brass-linen`, randomize `true`): `oxblood-brass-linen` = oxblood cloth, worn brass and raw linen | `forest-pale-gold` = deep forest cloth, pale gold and ivory | `midnight-silver-slate` = midnight blue cloth, slate and soft silver
- **composition** (default `low-emblem`, randomize `true`): `low-emblem` = one small embossed emblem or vignette placed low with a large open calm open area above | `centered-medallion` = one centered medallion motif framed by woven texture and generous margins | `spine-echo` = a slim vertical motif at one edge and a tiny lower emblem
- **surface** (default `woven-cloth`, randomize `true`): `woven-cloth` = visible fine woven cloth weave with soft wear at the edge | `debossed-paper` = matte paper grain with blind-debossed motif and subtle foil sheen | `aged-leather` = soft aged leather texture with restrained patina

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- live-type-field-clear
- single-focal-point
- no-lettering-in-art

## Evidence / references
- book-interiors 09/novel-cover
- design-intelligence L14 calm-zone cover design
- design-intelligence L12 poster-look-fusions#old-masters

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style literary-clothbound-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
