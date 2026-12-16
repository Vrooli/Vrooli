# Bold Flat Editorial Illustration (`bold-flat-editorial-illustration`)

Confident flat editorial illustration with clear shapes, purposeful colour and clean negative space for explainer spreads.

Role: `illustration` · medium: `either` · book types: `illustrated-nonfiction`, `exercise-workbook`, `prompt-journal`, `chapter-book`, `activity-workbook`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `historic-movements#historic-movements-bauhaus-1919-1933` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#editorial-brutalism` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Bold flat editorial illustration for a page about {subject}. Clear geometric shapes, limited purposeful palette, expressive simplification and confident flat colour with subtle paper grain, one strong focal idea and uncluttered negative space. {palette} {mood} {surface} No typography, labels, arrows with words, letters, numbers or logos.
```

Negative: photorealistic, clutter, many small elements, 3d render, gradient mesh, fake diagram labels, typography, letters, numbers, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `cobalt-coral-butter`, randomize `true`): `cobalt-coral-butter` = cobalt blue, coral red and butter cream | `forest-ochre-ivory` = forest green, ochre and warm ivory | `plum-teal-paper` = plum, teal and soft paper white
- **mood** (default `clear-explanatory`, randomize `true`): `clear-explanatory` = clear explanatory tone with direct confident shapes | `warm-human` = warm human tone with approachable rounded forms | `curious-wonder` = curious wonder with a slight sense of scale and discovery
- **surface** (default `flat-paper`, randomize `true`): `flat-paper` = clean flat colour with subtle paper grain | `riso-overprint` = two-colour risograph overprint with gentle misregistration | `cut-shape` = cut-paper shapes with soft tiny shadows

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- single-focal-point

## Evidence / references
- book-interiors 08/accent-colour-rotation-per-article
- design-intelligence L12 poster-looks-tested-recipes#editorial-brutalism

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style bold-flat-editorial-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
