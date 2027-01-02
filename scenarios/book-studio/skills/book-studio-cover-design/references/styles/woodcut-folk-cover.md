# Woodcut & Folk Print Cover (`woodcut-folk-cover`)

Bold carved linocut/woodblock shapes and hand-printed texture.

Role: `cover` · medium: `either` · book types: `picture-book`, `chapter-book`, `illustrated-nonfiction`, `novel`, `prompt-journal`, `activity-workbook`, `manga`, `webtoon` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-look-fusions#poster-look-fusions-colour-woodblock-prints-c-1760-1860` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a folk woodcut story about {subject}. Bold carved linocut and woodblock print with confident gouge marks, simplified flat forms, limited ink palette, hand-pressed texture and slightly irregular edges, strong readable silhouette and rhythm. {palette} {composition} {surface} Keep a quiet uncarved field for a calm open area; no lettering, numbers or emblems resembling text.
```

Cover instruction: Think carved negative space: use positive/negative shape contrast and keep one hero motif; the calm open area should read as calm uncarved paper. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: photographic detail, smooth airbrushed gradient, 3d render, delicate vector clipart, many colors, clutter, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.84,
    "title_weight": 700,
    "title_tracking": "-0.015em",
    "title_line_height": 0.97,
    "title_case": "none",
    "subtitle_style": "serif-italic",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": [
    "paper-grain"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `black-vermilion`, randomize `true`): `black-vermilion` = black, vermilion red and cream paper | `indigo-ochre` = indigo, ochre and warm unbleached paper | `forest-rust` = forest green, rust red and bone white
- **composition** (default `folk-scene`, randomize `true`): `folk-scene` = a compact folk scene with large carved shapes and a quiet sky field | `emblem-creature` = one carved emblem-like creature or plant centered in open paper | `layered-hills` = rhythmic carved hills/trees with a calm foreground calm open area
- **surface** (default `hand-pressed`, randomize `true`): `hand-pressed` = visible hand-press texture, ink squash and paper fibre | `rough-gouge` = rough expressive gouge marks with uneven carved edges | `clean-carve` = clean woodblock impression with crisp carved shapes

## Routes

- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- shape-silhouette-readability
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 poster-look-fusions#colour-woodblock-prints
- book-interiors 01/cover-title-is-art
- design-intelligence L14 thumbnail legibility

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style woodcut-folk-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
