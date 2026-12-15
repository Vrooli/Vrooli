# Botanical Herbarium Cover (`botanical-herbarium-cover`)

Antique botanical plate / pressed specimens with fine engraved linework and restrained washes.

Role: `cover` · medium: `raster` · book types: `picture-book`, `illustrated-nonfiction`, `chapter-book`, `novel`, `prompt-journal` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)
- `mood-print-looks#mood-print-looks-botanical-general` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Book cover art for a book about {subject}. Antique botanical plate and pressed-herbarium composition, fine engraved contour linework with restrained transparent watercolor washes, warm cream paper grain, specimen-like precision and quiet asymmetry. {palette} {composition} {surface} Leave a clean low-detail title field and one clear focal specimen; no typography or symbols resembling letters.
```

Cover instruction: Reserve a calm, uncluttered title-safe area (25-35% of the cover) with strong local contrast; keep the focal specimen away from the trim and title field; design for legibility at 100 px tall.

Negative: modern clipart, plastic 3d render, neon colour, photographic stock, busy all-over pattern, dense small detail behind title area, typography, letters, numbers, logo, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `warm-herbarium`, randomize `true`): `warm-herbarium` = muted sage, ochre and ink on warm cream | `cool-apothecary` = slate blue-green, bone white and charcoal | `dark-herbarium` = deep forest green and antique gold on aged cream
- **composition** (default `single-specimen`, randomize `true`): `single-specimen` = one dominant specimen with generous empty paper | `specimen-arc` = a delicate arc of three related specimens around the quiet title field | `field-cluster` = a compact specimen cluster anchored low on the cover
- **surface** (default `aged-paper`, randomize `true`): `aged-paper` = subtle aged laid-paper texture and soft edge wear | `clean-plate` = clean museum plate paper with minimal grain | `letterpress` = gentle letterpress ink bite and organic print texture

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- title-contrast-on-art
- no-lettering-in-art
- single-focal-point

## Evidence / references
- design-intelligence L12 poster-looks-tested-recipes#botanical
- book-interiors 01/cover-title-is-art
- design-intelligence L14 cover calm-zone/thumbnail

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style botanical-herbarium-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
