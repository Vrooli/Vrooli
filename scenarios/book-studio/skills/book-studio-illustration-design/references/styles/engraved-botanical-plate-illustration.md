# Engraved Botanical Plate (`engraved-botanical-plate-illustration`)

Antique scientific/engraved plate with fine stipple and specimen detail.

Role: `illustration` · medium: `raster` · book types: `illustrated-nonfiction`, `chapter-book`, `novel`, `prompt-journal`, `exercise-workbook`, `activity-workbook`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-contour-lines` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Antique engraved scientific plate illustrating {subject}. Fine steel-engraving stipple and crosshatching, restrained sepia or ink palette on warm ivory paper, elegant specimen presentation, accurate structure and quiet museum-plate composition. {ink} {detail} {surface} Keep the requested caption/quiet text zone clear of ornament; no lettering or numbers inside the artwork.
```

Negative: modern clipart, photo, 3d render, neon colour, random clutter, dense detail over text zone, typography, letters, numbers, watermark, signature, frame

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **ink** (default `sepia-ink`, randomize `true`): `sepia-ink` = warm sepia ink on ivory antique paper | `blue-black` = cool blue-black ink on bone paper | `multi-wash` = hand-tinted watercolor over fine ink line
- **detail** (default `fine-detail`, randomize `true`): `fine-detail` = fine museum-plate stipple and precise hatching | `bold-engrave` = bolder engraved lines with confident graphic contrast | `soft-wash` = light ink contour with restrained transparent washes
- **surface** (default `laid-paper`, randomize `true`): `laid-paper` = aged laid paper with fine texture | `clean-ivory` = clean ivory plate paper with minimal tone | `soft-foxing` = antique paper with subtle foxing and edge warmth

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- detail-hierarchy

## Evidence / references
- design-intelligence L12 poster-looks-tested-recipes#botanical
- book-interiors 08/illustrated-nonfiction-grid

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style engraved-botanical-plate-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
