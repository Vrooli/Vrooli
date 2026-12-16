# Isometric Explainer Illustration (`isometric-explainer-illustration`)

Clean isometric system or cutaway illustration that makes a process or structure legible in one glance.

Role: `illustration` · medium: `either` · book types: `illustrated-nonfiction`, `exercise-workbook`, `prompt-journal`, `activity-workbook`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-blueprint-grid` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#tech-spec` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Clean isometric explainer illustration for a page about {subject}. One coherent three-dimensional cutaway or system diagram in tidy isometric projection, restrained editorial palette, soft consistent shadows, clearly separated components and generous plain background. {palette} {mood} {surface} No labels, arrows, letters, numbers, captions, logos or text-like markings.
```

Negative: fake diagram labels, arrows with words, cluttered flowchart, photorealistic, busy background, tiny unreadable detail, typography, letters, numbers, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `paper-teal-rust`, randomize `true`): `paper-teal-rust` = paper white, deep teal and rust accents | `navy-mint-sand` = navy, soft mint and warm sand | `slate-mustard-cream` = slate grey, mustard and cream
- **mood** (default `clear-cutaway`, randomize `true`): `clear-cutaway` = clean cutaway with one openly revealed layer | `small-scene` = a compact isometric vignette of the process happening in place | `exploded-parts` = ordered exploded components hovering in tidy alignment
- **surface** (default `matte-vector`, randomize `true`): `matte-vector` = clean matte vector surfaces with subtle grain | `blueprint-tint` = soft blueprint tint with fine line detail | `paper-model` = tactile paper-model elevation with soft shadows

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- single-focal-point

## Evidence / references
- book-interiors 08/hero-anchored-to-edge-text-fills-remainder
- design-intelligence L12 poster-looks-tested-recipes#tech-spec

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style isometric-explainer-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
