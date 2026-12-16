# Domestic Still Life Illustration (`domestic-still-life-illustration`)

Small quiet interior still life with tactile ink or pencil and soft window light.

Role: `illustration` · medium: `either` · book types: `prompt-journal`, `activity-workbook`, `illustrated-nonfiction`, `novel`, `chapter-book`, `exercise-workbook` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#bitmap-editorial` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior domestic still-life illustration for a page about {subject}. One modest tabletop or windowsill arrangement observed in soft natural light: a cup, book, plant or simple everyday object with tactile pencil and restrained watercolour or ink wash, generous paper ground and calm negative space. {object} {palette} {surface} Render no lettering, labels, numbers or text-like marks.
```

Negative: busy clutter, many objects, harsh flash, plastic 3d, stock photo, typography, letters, numbers, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **object** (default `cup-and-cloth`, randomize `true`): `cup-and-cloth` = a ceramic cup, folded cloth and one small object on a plain table | `window-plant` = a small potted plant on a windowsill beside a plain notebook | `books-and-bowl` = a short stack of blank books beside a simple bowl on a wooden surface
- **palette** (default `oat-sage-rust`, randomize `true`): `oat-sage-rust` = oat cream, soft sage and a rust accent | `ink-tea-apricot` = ink blue, tea brown and pale apricot | `dusk-lilac-sand` = slate lilac, warm sand and cool shadow
- **surface** (default `pencil-wash`, randomize `true`): `pencil-wash` = soft pencil line with light transparent watercolour wash on paper | `ink-line` = fine editorial ink line with one flat accent wash | `matte-gouache` = matte gouache with subtle paper texture

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- no-lettering-in-art
- quiet-zone-clear
- single-focal-point

## Evidence / references
- book-interiors 06/prompt-journal-illustration
- templates/design/aesthetics surfaces-materials-finishes#surfaces-materials-finishes-paper

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style domestic-still-life-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
