# Letterpress Abstract Cover (`letterpress-abstract-cover`)

Tactile letterpress and relief-print abstraction with two or three inks, rough paper texture and a holding field for a serif title.

Role: `cover` · medium: `either` · book types: `novel`, `chapter-book`, `illustrated-nonfiction`, `prompt-journal`, `activity-workbook`, `exercise-workbook` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-looks-tested-recipes#editorial-brutalism` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `poster-look-fusions#poster-look-fusions-colour-woodblock-prints-c-1760-1860` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only relief-print abstraction for a book about {subject}. Two or three overprinted ink shapes and one quiet emblem or landscape fragment pressed into textured paper, visible letterpress bite and slight ink irregularity, generous open paper for live type. {palette} {composition} {surface} Render no lettering, letters, numerals, stamps or signatures.
```

Cover instruction: Make the print feel physical and restrained: one bold shape or small emblem with imperfect ink and generous paper, enough calm field for a serif title. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: digital gradient, glossy mockup, many small shapes, cluttered collage, neon, plastic 3d, typography, letters, numbers, logo, watermark, signature, border, words, title text

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "plinth",
    "title_zone": "top",
    "title_scale": 0.82,
    "title_weight": 700,
    "title_tracking": "0.01em",
    "title_line_height": 1.02,
    "title_case": "none",
    "subtitle_style": "serif-italic",
    "author_style": "caps",
    "accent_rule": false
  },
  "image_effects": [
    "paper-grain",
    "muted-color"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `two-ink-rust-ink`, randomize `true`): `two-ink-rust-ink` = two-ink relief print in rust red and ink blue-black on warm cream paper | `ochre-slate-paper` = ochre and slate grey ink on toothy off-white paper | `forest-coral-cream` = deep forest green and muted coral on cream paper
- **composition** (default `one-emblem-low`, randomize `true`): `one-emblem-low` = one small relief emblem low on the page with a large open paper field above | `horizon-block` = one broad abstract horizon or block across the lower third with generous empty paper | `side-stripe` = one bold printed stripe or arch along one side with a large calm field beside it
- **surface** (default `rough-paper`, randomize `true`): `rough-paper` = rough cotton paper with visible tooth and uneven ink edges | `overprint` = slightly offset overprinted inks with soft show-through | `clean-impression` = crisp relief impression with subtle paper bite

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- live-type-field-clear
- quiet-zone-contrast
- no-lettering-in-art

## Evidence / references
- templates/design/aesthetics poster-looks-tested-recipes#editorial-brutalism
- book-interiors 06/cover-typography-hierarchy

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style letterpress-abstract-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
