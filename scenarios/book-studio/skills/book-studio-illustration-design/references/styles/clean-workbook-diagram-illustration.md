# Clean Workbook Diagram Illustration (`clean-workbook-diagram-illustration`)

Clear instructional spot art and gentle diagrams with bold silhouettes, flat colour and open paper ground.

Role: `illustration` · medium: `raster` · book types: `exercise-workbook`, `activity-workbook`, `illustrated-nonfiction`, `prompt-journal`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `poster-looks-tested-recipes#neo-swiss` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-blueprint-grid` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-square-dot-grid` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior educational illustration for a workbook about {subject}. Clean instructional spot illustration and gentle diagram: bold simple silhouettes, two or three disciplined flat colours, generous white paper ground, crisp edges, friendly clarity and strong readability at small print size. {palette} {composition} {surface} Show only the requested object or simple sequence; no letters, labels, numbers, arrows with text or watermark.
```

Negative: cluttered scene, muddy shading, photorealistic texture, dark background, tiny illegible detail, text, labels, numbers, logo, watermark, signature, frame, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `navy-marigold-paper`, randomize `true`): `navy-marigold-paper` = deep navy ink, marigold accent and paper white | `teal-coral-white` = teal, coral accent and clean white | `ink-sage-cream` = charcoal ink, sage green and warm cream
- **composition** (default `isolated-object`, randomize `true`): `isolated-object` = one isolated object or small group centered on clean paper with generous margin | `three-step-row` = a simple left-to-right three-step visual sequence of the same object | `cutaway-callout` = a simple cutaway or exploded object view with a few clean shape-only callout markers
- **surface** (default `flat-print`, randomize `true`): `flat-print` = clean flat print shapes with very subtle paper grain | `pencil-shape` = friendly graphite outline with flat colour fill | `riso-two-colour` = two-colour risograph overprint with slight texture

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- 1bit-ink-readability
- quiet-zone-clear
- no-lettering-in-art
- small-size-clarity

## Evidence / references
- book-interiors 06/workbook-art
- book-interiors 07/art-share-floor
- design-intelligence L14 print legibility

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style clean-workbook-diagram-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
