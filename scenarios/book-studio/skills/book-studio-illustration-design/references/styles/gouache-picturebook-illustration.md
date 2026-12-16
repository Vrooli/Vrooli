# Gouache Picture-Book Illustration (`gouache-picturebook-illustration`)

Luminous hand-painted gouache/colored-pencil spread art with tactile pigment and character warmth.

Role: `illustration` · medium: `raster` · book types: `picture-book`, `board-book`, `early-reader`, `illustrated-nonfiction` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-impressionist-painting` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior book illustration for a page about {subject}. Luminous hand-painted gouache and colored-pencil illustration on textured paper, warm restrained palette, visible brushwork and pigment edges, expressive character pose and story-rich environment, clear focal hierarchy, soft atmospheric depth. {palette} {lighting} {surface} Keep the requested quiet area calm and low-detail for live type; no lettering, signage or text.
```

Negative: generic clipart, plastic 3d render, stock vector, oversaturated primary colours, muddy detail, text, letters, numbers, watermark, signature, border, cropped focal subject

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `warm-storybook`, randomize `true`): `warm-storybook` = warm ochre, dusty rose, sage and creamy paper | `twilight-cool` = blue-violet dusk, moon cream and soft amber | `sunny-garden` = leaf green, butter yellow, terracotta and white
- **lighting** (default `golden-side`, randomize `true`): `golden-side` = warm low side light and soft long shadows | `overcast-soft` = soft overcast daylight and gentle muted colour | `moonlit` = cool moonlight with warm window/ lantern accents
- **surface** (default `visible-gouache`, randomize `true`): `visible-gouache` = visible gouache brush strokes and paper tooth | `pencil-gouache` = colored-pencil line and soft gouache fill | `pastel-soft` = soft dry pastel texture with gentle edge grain

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- one-drawing-hand
- quiet-zone-clear
- no-lettering-in-art
- character-consistency

## Evidence / references
- book-interiors 02/book-dash-type-table
- book-interiors 01/text-zone-table
- book-interiors 07/one-hand-one-voice

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style gouache-picturebook-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
