# Comic Ink Illustration (`comic-ink-illustration`)

Graphic-novel ink panel art with spot blacks, hatching and selective spot colour.

Role: `illustration` · medium: `either` · book types: `comic-graphic-novel`, `manga`, `chapter-book`, `illustrated-nonfiction`, `webtoon` · image-tools preset: `book_art_comic_ink`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-halftone` (from `templates/design/aesthetics`)
- `poster-look-fusions#poster-look-fusions-old-masters-oil-c-1400-1700` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior comic/graphic-novel panel illustration for {subject}. Cinematic graphic-novel ink, expressive brush contours, controlled spot blacks, purposeful hatching, dramatic legible staging, textured hand-inked marks, selective limited-colour accents and strong silhouette. {palette} {linework} {lighting} Keep panel/balloon areas clear of baked lettering; no speech balloons, captions, text or logos.
```

Negative: photorealism, flat clipart, uniform digital outline, muddy blacks, unreadable tiny detail, speech bubbles, lettering, text, watermark, signature, cropped faces, extra limbs

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `black-cream-accent`, randomize `true`): `black-cream-accent` = black ink, warm cream and one red-orange accent | `duotone-blue` = black ink, cool blue and paper white | `muted-comic` = black ink, dusty green and ochre on cream
- **linework** (default `brush-contour`, randomize `true`): `brush-contour` = expressive brush contours with confident spot blacks | `pen-hatch` = energetic pen line with dense directional hatching | `clean-ink` = clean bold ink line with minimal hatching
- **lighting** (default `dramatic-stage`, randomize `true`): `dramatic-stage` = dramatic cinematic light with large shadow shapes | `moody-backlight` = moody backlight and strong silhouette | `clear-adventure` = clear high-contrast adventure daylight

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- panel-safe-area
- no-lettering-in-art
- quiet-balloon-space
- ink-readability

## Evidence / references
- book-interiors 03/three-tier-default
- book-interiors 04/lettering-is-a-separate-layer
- book-interiors 07/one-hand-one-voice

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style comic-ink-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
