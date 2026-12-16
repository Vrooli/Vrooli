# Mid-Century Geometric Illustration (`midcentury-geometric-illustration`)

Flat geometric cut-paper illustration with limited palette and diagram clarity.

Role: `illustration` · medium: `either` · book types: `picture-book`, `illustrated-nonfiction`, `chapter-book`, `exercise-workbook`, `activity-workbook`, `prompt-journal`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `historic-movements#historic-movements-googie-mid-century-kitsch-1940-1960` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#line-and-spectrum` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior mid-century geometric illustration for {subject}. Flat cut-paper geometric composition, simplified representational forms, limited spot-colour palette, generous flat fields, subtle screenprint grain and clear diagram-like organisation. {palette} {composition} {surface} Keep the requested text area as flat open colour; no lettering, labels or numbers.
```

Negative: photograph, glossy 3d, complex texture, tiny detail, messy composition, many colours, typography, letters, numbers, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `mustard-slate`, randomize `true`): `mustard-slate` = mustard, slate blue, cream and burnt orange | `teal-coral` = teal, coral, bone and charcoal | `olive-ochre` = olive, ochre, dusty pink and paper cream
- **composition** (default `layered-shapes`, randomize `true`): `layered-shapes` = overlapping simple shapes building a clear scene | `emblematic-object` = one simplified hero object with geometric supporting forms | `landscape-bands` = horizontal layered landscape bands with open text field
- **surface** (default `screenprint`, randomize `true`): `screenprint` = subtle screenprint grain and slight misregistration | `flat-paper` = flat paper-cut shapes with faint shadows | `riso-grain` = soft riso grain on uncoated paper

## Routes

- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- diagram-clarity
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 poster-looks-tested-recipes#line-and-spectrum
- book-interiors 08/illustrated-nonfiction-grid

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style midcentury-geometric-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
