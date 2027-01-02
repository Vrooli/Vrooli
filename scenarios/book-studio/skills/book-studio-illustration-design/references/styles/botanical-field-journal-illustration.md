# Botanical Field-Journal Illustration (`botanical-field-journal-illustration`)

Ink-and-wash field-journal studies with fresh natural observation and generous paper margin.

Role: `illustration` · medium: `raster` · book types: `prompt-journal`, `illustrated-nonfiction`, `chapter-book`, `novel` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)
- `mood-print-looks#mood-print-looks-botanical-general` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior book illustration for a journal or nonfiction page about {subject}. Fresh botanical field-journal study: fine ink observation with transparent watercolor wash, natural asymmetry, delicate vein and texture marks, soft paper ground, generous margin and calm scientific charm. {palette} {composition} {surface} Keep the study isolated and low-detail around edges for text space; no letters, labels or numerals.
```

Negative: dense encyclopedia grid, heavy black fill, neon colour, photographic texture, plastic 3d, text, labels, numbers, annotations, watermark, signature, frame, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `sage-ochre-cream`, randomize `true`): `sage-ochre-cream` = sage green, ochre and warm cream paper | `berry-ink-bone` = muted berry, ink blue and bone paper | `olive-terracotta-linen` = olive, terracotta and linen white
- **composition** (default `single-specimen`, randomize `true`): `single-specimen` = one specimen study with a small secondary leaf or seed form and open margin | `scattered-study` = two or three related small natural objects floating with airy spacing | `branch-arc` = one gentle curved branch or stem forming a loose arc around open space
- **surface** (default `ink-watercolor`, randomize `true`): `ink-watercolor` = fine water-resistant ink line with transparent watercolour wash | `soft-graphite-wash` = soft graphite observation with a pale wet wash | `dry-brush-paper` = dry-brush ink and chalky pigment on textured paper

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- small-size-clarity

## Evidence / references
- book-interiors 06/prompt-journal-art
- design-intelligence L12 poster-looks-tested-recipes#botanical
- book-interiors 08/illustrated-nonfiction

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style botanical-field-journal-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
