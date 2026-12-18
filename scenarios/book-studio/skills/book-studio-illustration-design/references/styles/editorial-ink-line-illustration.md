# Editorial Ink Line Illustration (`editorial-ink-line-illustration`)

Fine pen-and-ink line drawings with open paper and controlled crosshatching.

Role: `illustration` · medium: `either` · book types: `chapter-book`, `novel`, `illustrated-nonfiction`, `activity-workbook`, `exercise-workbook`, `prompt-journal`, `interactive-lesson` · image-tools preset: `book_art_line_art`

## Project aesthetic references
- `poster-looks-tested-recipes#bitmap-editorial` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-contour-lines` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior book line illustration for a subject/place about {subject}. Refined monochrome pen-and-ink line drawing, confident contour hierarchy, open paper, delicate crosshatching only in shadow, isolated readable silhouette, deliberate negative space and sophisticated hand-drawn mark-making. {line_weight} {hatching} {collaboration} Preserve the requested subject only; no text, labels, borders or signatures.
```

Negative: photograph, muddy grayscale wash, dense black fill, tiny scratchy detail, clutter, frame, lettering, text, watermark, signature, cropped subject, extra objects

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **line_weight** (default `fine-contour`, randomize `true`): `fine-contour` = fine confident contour line with occasional heavier accent strokes | `brush-ink` = expressive variable-weight brush ink line | `technical-pen` = precise even technical-pen linework
- **hatching** (default `sparse-hatch`, randomize `true`): `sparse-hatch` = sparse controlled hatching only in deep shadow | `cross-contour` = cross-contour hatching following form | `stipple-shadow` = fine stipple texture in shadow areas
- **collaboration** (default `clean-line`, randomize `true`): `clean-line` = clean finished line art suitable for 1-bit print | `open-or-white` = open line art with generous blank paper for hand colouring | `wash-accent` = black open line with optional one-colour flat accent wash

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- 1bit-ink-readability
- quiet-zone-clear
- no-lettering-in-art

## Evidence / references
- book-interiors 09/illustrated-novel
- design-intelligence L14 print line art
- book-interiors 07/art-share-floor

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style editorial-ink-line-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
