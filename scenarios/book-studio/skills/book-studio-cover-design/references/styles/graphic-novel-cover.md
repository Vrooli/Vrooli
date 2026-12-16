# Graphic Novel Cover (`graphic-novel-cover`)

Dynamic graphic-novel cover with bold ink shapes, limited palette, diagonal energy and one iconic figure or moment.

Role: `cover` · medium: `either` · book types: `comic-graphic-novel`, `manga`, `webtoon`, `chapter-book` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-halftone` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#duotone-anime` (from `templates/design/aesthetics`)
- `historic-movements#historic-movements-constructivism-agitprop-c-1915-1935` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a graphic about {subject}. Dynamic comic illustration: one iconic figure or pivotal moment in strong silhouette, bold ink line and graphic shadow, tilted diagonal composition, restrained two or three colour palette with halftone texture and energetic negative space for open calm space. {palette} {composition} {surface} No speech balloons, captions, sound effects, letters, numbers, logos or text-like symbols.
```

Cover instruction: Graphic- artwork energy: one iconic figure or object, strong diagonal or low-angle composition, graphic ink and flat limited colour, clear calm open area, thumbnail-readable silhouette. Absolutely no speech balloons, panel borders with fake lettering, sound effects, logos or text. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: speech balloon, comic panel borders, sound effect letters, manga screentone text, busy crowd, photorealistic, fake typography, letters, numbers, logo, watermark, signature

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
    "title_case": "uppercase",
    "subtitle_style": "sans",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": []
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `ink-coral-cream`, randomize `true`): `ink-coral-cream` = black ink, coral red and warm cream | `indigo-mustard-bone` = indigo, mustard yellow and bone white | `forest-pink-chalk` = deep forest, hot pink accent and chalk
- **composition** (default `diagonal-hero`, randomize `true`): `diagonal-hero` = one dramatic figure rising on a strong diagonal with open calm open area above | `close-icon` = one iconic close-up object or figure edge with bold graphic shadow and open side field | `low-angle-moment` = a low-angle pivotal moment with sweeping motion lines and calm upper sky
- **surface** (default `ink-halftone`, randomize `true`): `ink-halftone` = bold brush ink with visible halftone dots and paper tooth | `screenprint` = limited-colour screenprint with slight misregistration | `high-contrast-paint` = high-contrast gouache with graphic black shadow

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
- book-interiors 03/three-tier-default
- design-intelligence L12 poster-looks-tested-recipes#duotone-anime
- design-intelligence L14 calm-zone cover design

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style graphic-novel-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
