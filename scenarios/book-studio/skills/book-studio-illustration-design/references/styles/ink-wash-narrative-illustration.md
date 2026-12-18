# Ink Wash Narrative Illustration (`ink-wash-narrative-illustration`)

Atmospheric ink and wash narrative scene with expressive brushwork, quiet negative space and literary restraint.

Role: `illustration` · medium: `raster` · book types: `chapter-book`, `novel`, `illustrated-nonfiction`, `picture-book`, `prompt-journal` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `mood-print-looks#mood-print-looks-ukiyo-e` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `style-fusions#style-fusions-japanese-ink-reeded-glass` (from `templates/design/aesthetics`)

## Prompt template

```text
Ink wash narrative illustration for a book scene about {subject}. Expressive sumi-like ink contours and layered transparent washes, soft negative space, restrained limited palette, strong focal figure or object with atmospheric depth and generous quiet area. {palette} {mood} {surface} No lettering, text, borders, frames or symbols resembling letters.
```

Negative: flat clipart, busy comic panel, oversaturated neon, photorealistic stock, typography, letters, numbers, watermark, signature, border, frame

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `indigo-wash-paper`, randomize `true`): `indigo-wash-paper` = indigo ink wash, warm grey and cream paper | `sepia-moss-mist` = sepia ink, moss green and pale mist | `charcoal-rose-paper` = charcoal, muted rose and soft paper white
- **mood** (default `quiet-encounter`, randomize `true`): `quiet-encounter` = quiet charged encounter with soft falling light | `distant-memory` = distant remembered scene softened by haze | `storm-clearing` = clearing storm light with decisive dark accents
- **surface** (default `rice-paper`, randomize `true`): `rice-paper` = absorbent rice paper with bleeding ink edges | `dry-brush` = dry-brush ink over grainy watercolour paper | `layered-wash` = layered transparent washes with delicate bloom

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- character-consistency

## Evidence / references
- book-interiors 08/three-weights-of-illustration
- design-intelligence L12 mood-print-looks#ukiyo-e

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style ink-wash-narrative-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
