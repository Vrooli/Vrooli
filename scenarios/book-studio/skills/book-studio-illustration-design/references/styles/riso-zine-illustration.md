# Risograph Zine Illustration (`riso-zine-illustration`)

Playful two/three-ink riso illustration with halftone and misregistration.

Role: `illustration` · medium: `raster` · book types: `prompt-journal`, `activity-workbook`, `picture-book`, `chapter-book`, `exercise-workbook`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `mood-print-looks#mood-print-looks-risograph` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-halftone` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior risograph zine illustration for {subject}. Two or three fluorescent-ish spot inks, coarse halftone, slight print misregistration, paper grain and bold hand-cut simplified shapes with playful energy. {palette} {composition} {surface} Keep the requested text zone a clean pale paper area; no lettering, labels or text.
```

Negative: glossy gradient, 3d render, photorealistic detail, many colours, dense clutter, typography, letters, numbers, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `pink-teal`, randomize `true`): `pink-teal` = riso pink, cobalt teal and cream paper | `orange-blue` = riso orange, bright blue and off-white | `green-yellow` = grass green, riso yellow and black on cream
- **composition** (default `central-motif`, randomize `true`): `central-motif` = one bold central motif with playful surrounding shapes | `overlap-shapes` = large overlapping abstracted objects | `simple-scene` = a simple flat scene with one clear focal action
- **surface** (default `misregistered`, randomize `true`): `misregistered` = visible misregistration and coarse halftone | `light-grain` = light riso grain and clean spot colours | `heavy-halftone` = bold halftone dots and paper fibre

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- spot-colour-discipline
- quiet-zone-clear
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 mood-print-looks#risograph
- book-interiors 07/one-hand-one-voice

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style riso-zine-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
