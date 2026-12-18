# Watercolor & Ink Storybook (`watercolor-ink-storybook`)

Loose ink line with transparent watercolor washes, wet edges and airy paper.

Role: `illustration` · medium: `raster` · book types: `picture-book`, `early-reader`, `chapter-book`, `illustrated-nonfiction`, `prompt-journal`, `activity-workbook` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `mood-print-looks#mood-print-looks-botanical-general` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-water-ripples` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior storybook illustration for a scene about {subject}. Confident loose ink drawing with transparent watercolor washes, wet-on-wet blooms, bright paper showing through, restrained limited palette, graceful line hierarchy and airy composition. {palette} {lighting} {surface} Keep the requested quiet text zone as open pale paper wash; no lettering, text or borders.
```

Negative: heavy opaque paint, dense crosshatching, photorealistic detail, 3d render, plastic colors, text, letters, numbers, watermark, signature, frame

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `air-pastoral`, randomize `true`): `air-pastoral` = soft sky blue, leaf green, dusty yellow and paper white | `twilight-wash` = indigo, plum, pale peach and cool paper | `seaside-wash` = turquoise, sand warm grey and coral
- **lighting** (default `bright-day`, randomize `true`): `bright-day` = clear soft daylight from the upper left | `mist-light` = diffuse misty light with glowing paper highlights | `golden-studio` = warm angled afternoon light and long wash shadows
- **surface** (default `wet-paper`, randomize `true`): `wet-paper` = visible wet watercolor blooms and rough paper grain | `crisp-wash` = clean transparent washes with faint pencil underdrawing | `ink-bleed` = expressive ink line with subtle bleed and splatter

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- one-drawing-hand
- quiet-zone-clear
- no-lettering-in-art

## Evidence / references
- book-interiors 01/picture-book-family
- book-interiors 07/one-hand-one-voice

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style watercolor-ink-storybook --title "<title>" --subject "<subject>" --seed 1 --json
```
