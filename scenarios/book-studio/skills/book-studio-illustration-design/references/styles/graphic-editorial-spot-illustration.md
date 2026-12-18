# Graphic Editorial Spot Illustration (`graphic-editorial-spot-illustration`)

Bold limited-colour editorial spot art that clarifies an idea with visual metaphor and clean shapes.

Role: `illustration` · medium: `raster` · book types: `illustrated-nonfiction`, `exercise-workbook`, `prompt-journal`, `chapter-book`, `novel`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `poster-looks-tested-recipes#line-and-spectrum` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#grainy-gradient` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-halftone` (from `templates/design/aesthetics`)

## Prompt template

```text
Graphic editorial spot illustration for a book page about {subject}. One clear visual metaphor or object, bold simplified geometry, confident limited palette, gentle halftone or grain, crisp silhouette, generous paper ground and intelligent negative space. {palette} {composition} {surface} No text, labels, diagrams with writing, logos or borders.
```

Negative: literal stock-photo scene, muddy colour, excessive detail, 3d render, neon gradient, text, letters, numbers, labels, logo, watermark, signature, frame, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `cobalt-tomato-cream`, randomize `true`): `cobalt-tomato-cream` = cobalt blue, tomato red and warm cream | `plum-mustard-paper` = plum, mustard and paper white | `forest-apricot-sand` = forest green, apricot and sand
- **composition** (default `single-metaphor`, randomize `true`): `single-metaphor` = one bold central object/metaphor with confident negative space | `overlap-shapes` = two or three simple overlapping shapes creating depth around one focal object | `edge-crop` = a large object cropped by one edge with small supporting shapes in open space
- **surface** (default `halftone-paper`, randomize `true`): `halftone-paper` = subtle halftone texture over flat shapes on paper | `screenprint-grain` = screen-print ink with slight misregistration and grain | `clean-cutout` = clean matte cutout shapes with soft contact shadow

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- single-focal-point
- small-size-clarity

## Evidence / references
- design-intelligence L12 poster-looks-tested-recipes#line-and-spectrum
- book-interiors 08/nonfiction-art
- book-interiors 07/art-share-floor

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style graphic-editorial-spot-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
