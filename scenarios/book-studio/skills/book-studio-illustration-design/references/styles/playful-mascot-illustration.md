# Playful Mascot Illustration (`playful-mascot-illustration`)

Friendly expressive mascot or character moment for activities and early learning with clear silhouette and open space.

Role: `illustration` · medium: `either` · book types: `activity-workbook`, `early-reader`, `exercise-workbook`, `board-book`, `picture-book`, `interactive-lesson` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `historic-movements#historic-movements-googie-mid-century-kitsch-1940-1960` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-felt` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Playful mascot illustration for an activity page about {subject}. One friendly, expressive animal or gentle character in a clear simple pose, bold readable silhouette, warm limited palette, subtle tactile paper texture, open background and inviting movement. {palette} {mood} {surface} No lettering, speech bubbles, letters, numbers, logos or text-like symbols.
```

Negative: scary, uncanny realistic animal, busy background, multiple characters, speech bubble, fake lettering, licensed character, plastic 3d, typography, letters, numbers, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `marigold-teal-paper`, randomize `true`): `marigold-teal-paper` = marigold, teal and warm paper cream | `coral-sage-cream` = soft coral, sage green and cream | `berry-sky-butter` = berry, sky blue and butter yellow
- **mood** (default `cheerful-help`, randomize `true`): `cheerful-help` = cheerful helpful pose showing or offering something | `curious-peek` = curious peeking pose with a gentle tilt | `small-adventure` = small purposeful step or hop with lively motion
- **surface** (default `paper-felt`, randomize `true`): `paper-felt` = soft cut-paper and felt texture with gentle shadow | `painted-flat` = clean painted flat shapes with warm edges | `crayon-grain` = gentle crayon grain and light watercolour texture

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- single-focal-point

## Evidence / references
- book-interiors 06/art-share-by-page-type
- design-intelligence L12 historic-movements#googie

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style playful-mascot-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
