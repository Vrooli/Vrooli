# Photographic Literary Cover (`photographic-literary-cover`)

Art-directed evocative photograph/painterly realism with cinematic quiet space.

Role: `cover` · medium: `raster` · book types: `novel`, `illustrated-nonfiction`, `chapter-book` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `reference-seeds#reference-seeds-1950s-fortune-covers` (from `templates/design/aesthetics`)
- `poster-look-fusions#poster-look-fusions-sports-photographs` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-blurred-photo` (from `templates/design/aesthetics`)

## Prompt template

```text
Literary photographic book cover art for a book about {subject}. Evocative editorial photograph / painterly photorealism with one telling object or place, cinematic restrained light, shallow depth, believable texture, film grain, muted sophisticated palette, and a large quiet low-detail region for the title. {palette} {composition} {surface} Do not depict a recognizable real person or a stock-photo setup; no text or signage.
```

Cover instruction: The image should suggest a story without illustrating plot mechanics; keep depth/contrast calm in the title zone and avoid faces looking into the title area.

Negative: stock-photo smile, corporate handshake, cluttered scene, busy background behind title, oversaturated Instagram look, plastic 3d, typography, letters, numbers, logo, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `muted-film`, randomize `true`): `muted-film` = muted olive, tobacco brown and soft cream light | `cool-noir` = cool blue-grey, pale concrete and warm window light | `sun-bleached` = sun-bleached sand, faded blue and dusty green
- **composition** (default `single-object`, randomize `true`): `single-object` = one evocative object on a quiet surface with generous empty space | `landscape-place` = a wide atmospheric place with a small human trace | `interior-frame` = a quiet interior seen through a doorway or window
- **surface** (default `fine-film`, randomize `true`): `fine-film` = fine 35mm film grain and gentle halation | `matte-paper` = matte photographic paper texture with soft tonal rolloff | `painterly-photo` = painterly photographic softness with subtle brush edge

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- title-contrast-on-art
- no-lettering-in-art
- no-recognizable-real-person

## Evidence / references
- design-intelligence L12 reference-seeds#1950s-Fortune-covers
- book-interiors 01/cover-title-is-art
- design-intelligence L14 cover calm-zone

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style photographic-literary-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
