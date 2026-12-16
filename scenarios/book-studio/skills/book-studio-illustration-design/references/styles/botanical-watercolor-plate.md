# Botanical Watercolor Plate (`botanical-watercolor-plate`)

Luminous botanical watercolor plate with precise natural detail, transparent washes and museum-paper calm.

Role: `illustration` · medium: `raster` · book types: `illustrated-nonfiction`, `prompt-journal`, `chapter-book`, `novel`, `activity-workbook` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `mood-print-looks#mood-print-looks-botanical-general` (from `templates/design/aesthetics`)

## Prompt template

```text
Botanical watercolor plate for a page about {subject}. Precise natural-history observation of one or a few related specimens, luminous transparent watercolour washes over fine ink or pencil contour, delicate veins and texture, soft paper grain, composed with generous museum-plate margin. {palette} {mood} {surface} No labels, numbers, Latin names, lettering, watermark or border text.
```

Negative: fake botanical labels, text, numbers, cluttered greenhouse scene, photographic stock, neon colour, plastic 3d, typography, letters, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `sage-ochre-cream`, randomize `true`): `sage-ochre-cream` = sage green, warm ochre and cream paper | `moss-berry-ivory` = moss, muted berry and soft ivory | `olive-slate-paper` = olive, slate shadow and pale paper
- **mood** (default `single-specimen`, randomize `true`): `single-specimen` = one main specimen with a small secondary study in open space | `seasonal-study` = a delicate seasonal branch or sequence arranged in quiet balance | `close-detail` = an intimate close study of one leaf, flower or seed structure
- **surface** (default `cold-press`, randomize `true`): `cold-press` = cold-press watercolor paper with visible tooth and soft blooms | `fine-ink-wash` = fine ink contour over transparent wash | `dry-brush-grain` = dry-brush texture and gentle granulation

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- single-focal-point

## Evidence / references
- book-interiors 08/three-weights-of-illustration
- design-intelligence L12 poster-looks-tested-recipes#botanical

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style botanical-watercolor-plate --title "<title>" --subject "<subject>" --seed 1 --json
```
