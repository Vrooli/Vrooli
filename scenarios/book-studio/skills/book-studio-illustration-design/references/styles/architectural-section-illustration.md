# Architectural Section Illustration (`architectural-section-illustration`)

Axonometric or sectional ink-and-wash explainer showing how a place or structure is put together.

Role: `illustration` · medium: `either` · book types: `illustrated-nonfiction`, `chapter-book`, `activity-workbook`, `exercise-workbook`, `prompt-journal`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-blueprint-grid` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-contour-lines` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior architectural explainer illustration for a page about {subject}. Clean axonometric or sectional view showing layers, structure and materials with fine ink linework and restrained flat watercolour washes, generous paper ground, clear focal arrangement. {linework} {palette} {surface} Show only the requested subject; no labels, arrows with text, numbers or lettering.
```

Negative: fake labels, text, numbers, arrows with words, cluttered construction site, photorealistic render, neon, plastic 3d, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **linework** (default `fine-ink`, randomize `true`): `fine-ink` = fine confident ink line with layered sectional cutaways | `graphite-axonometric` = soft graphite axonometric with delicate shading | `cut-paper-section` = clean cut-paper layered section with crisp edges
- **palette** (default `blueprint-ochre-sage`, randomize `true`): `blueprint-ochre-sage` = blueprint blue-grey, warm ochre and muted sage | `ink-teal-sand` = sepia ink, deep teal and pale sand | `slate-coral-cream` = slate grey, muted coral and cream
- **surface** (default `watercolour-paper`, randomize `true`): `watercolour-paper` = light transparent watercolour wash on warm paper | `flat-wash` = clean flat colour with subtle paper grain | `riso-line` = two-colour riso line with subtle misregistration

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- no-lettering-in-art
- quiet-zone-clear
- single-focal-point

## Evidence / references
- book-interiors 08/architectural-section-explainer
- templates/design/aesthetics surfaces-materials-finishes#surfaces-materials-finishes-blueprint-grid

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style architectural-section-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
