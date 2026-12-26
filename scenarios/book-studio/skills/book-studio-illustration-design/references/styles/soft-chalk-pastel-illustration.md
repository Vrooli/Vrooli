# Soft Chalk & Pastel Illustration (`soft-chalk-pastel-illustration`)

Velvety pastel and pencil texture with quiet warm light and gentle low-contrast detail.

Role: `illustration` · medium: `raster` · book types: `picture-book`, `prompt-journal`, `chapter-book`, `early-reader`, `illustrated-nonfiction` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-impressionist-painting` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior illustration for a quiet scene about {subject}. Soft chalk pastel and colored-pencil drawing on toothy paper, velvety edges, gentle warm light, muted harmonious palette, low-contrast detail and dreamy textured atmosphere. {palette} {lighting} {surface} Keep the requested text zone quiet and simple; no lettering, text or borders.
```

Negative: hard digital vector, glossy 3d, neon colour, sharp photographic detail, cluttered texture, typography, letters, numbers, watermark, signature, frame

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `oat-rose-sage`, randomize `true`): `oat-rose-sage` = oat cream, dusty rose, sage and soft brown | `dusk-lilac` = dusk lavender, blue-grey, pale gold and cream | `seaside-pastel` = pale sea-green, sand, coral and mist white
- **lighting** (default `soft-window`, randomize `true`): `soft-window` = soft window light and gentle shadow edges | `dusk-glow` = low dusk glow with muted contrast | `morning-mist` = bright morning mist and pale luminous paper
- **surface** (default `toothy-pastel`, randomize `true`): `toothy-pastel` = visible pastel tooth and soft smudged edges | `pencil-grain` = fine colored-pencil hatching and soft grain | `chalk-blend` = blended chalk texture with luminous paper showing through

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- low-contrast-under-text

## Evidence / references
- book-interiors 02/leading-ratio
- book-interiors 07/one-hand-one-voice

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style soft-chalk-pastel-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
