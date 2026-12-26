# Portrait Charcoal Illustration (`portrait-charcoal-illustration`)

Expressive charcoal or graphite portrait plate with tender character observation and quiet paper ground.

Role: `illustration` · medium: `raster` · book types: `novel`, `chapter-book`, `illustrated-nonfiction` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `poster-look-fusions#poster-look-fusions-old-masters-oil-c-1400-1700` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-speckled-graphite` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Expressive charcoal portrait illustration for a literary book about {subject}. Sensitive graphite and charcoal drawing of one character or pair, natural gesture and emotion, smudged tonal shadows and crisp highlights on warm paper, generous quiet paper ground and classical plate restraint. {palette} {mood} {surface} No lettering, text, frame, watermark or symbols.
```

Negative: uncanny photorealistic face, plastic 3d, oversaturated colour, busy background, multiple crowded faces, typography, letters, numbers, watermark, signature, border, frame

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `charcoal-sepia-paper`, randomize `true`): `charcoal-sepia-paper` = charcoal black, warm sepia and cream paper | `graphite-blue-grey` = graphite grey, cool blue shadow and ivory | `umber-chalk-ochre` = umber, chalk white and pale ochre
- **mood** (default `quiet-portrait`, randomize `true`): `quiet-portrait` = quiet three-quarter portrait with a thoughtful gaze | `hands-and-face` = expressive hands and partial face observed closely | `two-figures` = two figures in calm conversation with simplified space
- **surface** (default `tooth-paper`, randomize `true`): `tooth-paper` = rough charcoal paper with visible tooth and smudge | `graphite-hatch` = precise graphite hatching with soft tonal ranges | `wash-charcoal` = charcoal over a thin sepia wash

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- character-consistency

## Evidence / references
- book-interiors 09/plate-placement
- book-interiors 08/three-weights-of-illustration

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style portrait-charcoal-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
