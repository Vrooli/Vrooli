# Linocut Print Illustration (`linocut-print-illustration`)

Bold carved relief-print illustration with limited inks and hand-made texture.

Role: `illustration` · medium: `either` · book types: `picture-book`, `chapter-book`, `illustrated-nonfiction`, `novel`, `prompt-journal`, `exercise-workbook`, `interactive-lesson` · image-tools preset: `book_art_line_art`

## Project aesthetic references
- `poster-look-fusions#poster-look-fusions-colour-woodblock-prints-c-1760-1860` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Interior book illustration for a scene about {subject}. Bold carved linocut/woodblock relief print with strong gouge marks, simplified flat shapes, limited ink colors and honest hand-pressed texture; clear silhouette and rhythm. {palette} {lighting} {surface} Reserve the requested title/text area as uncarved quiet paper; no lettering or numbers.
```

Negative: soft airbrush, photorealistic detail, 3d render, many gradients, tiny clutter, typography, letters, numbers, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `black-cream`, randomize `true`): `black-cream` = black ink on warm cream paper | `indigo-cream` = indigo and rust red on cream paper | `forest-ochre` = forest black-green and ochre on bone paper
- **lighting** (default `high-contrast`, randomize `true`): `high-contrast` = hard high-contrast carved shadow shapes | `soft-relief` = gentle relief with midtone carved hatching | `dramatic-side` = dramatic side light with large positive/negative shapes
- **surface** (default `hand-pressed`, randomize `true`): `hand-pressed` = visible hand-press grain and slightly uneven edges | `rough-gouge` = rough expressive gouge marks | `crisp-relief` = crisp clean relief impression

## Routes

- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- ink-coverage-check
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 poster-look-fusions#colour-woodblock-prints
- book-interiors 07/one-hand-one-voice

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style linocut-print-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
