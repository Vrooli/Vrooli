# Nocturne Landscape Illustration (`nocturne-landscape-illustration`)

Quiet blue-hour landscape wash with one warm light and soft atmospheric depth.

Role: `illustration` · medium: `either` · book types: `novel`, `chapter-book`, `illustrated-nonfiction`, `prompt-journal`, `picture-book` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `poster-looks-tested-recipes#soft-focus-screened` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior atmospheric landscape illustration for a scene about {subject}. Quiet blue-hour or dusk scene with soft layered depth, restrained watercolour or matte ink washes, one small warm light, generous negative space and a clear focal point. {palette} {mood} {surface} Render no lettering, words, numbers, labels or marks resembling text.
```

Negative: busy crowd, bright daylight, oversaturated colour, plastic 3d, stock photo, lettering, text, numbers, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **mood** (default `quiet-dusk`, randomize `true`): `quiet-dusk` = a quiet dusk with one lit window or lamp and soft falling shadow | `after-rain` = a still evening after rain with gentle reflections and clear air | `moonlit-path` = a moonlit path or shore with soft distant light and calm depth
- **palette** (default `indigo-amber-cream`, randomize `true`): `indigo-amber-cream` = deep indigo, warm amber and pale cream | `teal-rose-sand` = slate teal, dusty rose and warm sand | `plum-gold-ink` = night plum, soft gold and ink blue
- **surface** (default `soft-watercolour`, randomize `true`): `soft-watercolour` = soft watercolour washes with bleeding ink edges on paper | `matte-paint` = quiet matte paint with subtle film grain | `ink-wash` = layered ink wash with reserved paper highlights

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- no-lettering-in-art
- quiet-zone-clear
- single-focal-point

## Evidence / references
- book-interiors 09/illustrated-novel
- templates/design/aesthetics poster-looks-tested-recipes#soft-focus-screened

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style nocturne-landscape-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
