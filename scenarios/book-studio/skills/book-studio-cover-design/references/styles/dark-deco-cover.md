# Dark Deco Cover (`dark-deco-cover`)

Jewel-toned Art Deco geometry, symmetry and restrained metallic glamour.

Role: `cover` · medium: `either` · book types: `novel`, `illustrated-nonfiction`, `chapter-book`, `prompt-journal`, `manga`, `webtoon` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `reference-seeds#reference-seeds-dark-deco` (from `templates/design/aesthetics`)
- `historic-movements#historic-movements-art-deco-1925-1940-dark-deco` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-fluted-reeded-glass` (from `templates/design/aesthetics`)

## Prompt template

```text
Art Deco illustration for a story about {subject}. Symmetrical stepped geometric composition, deep jewel-toned palette with restrained metallic gold or brass linework, subtle fluted/reeded glass or lacquer texture, elegant elongated shapes and dramatic chiaroscuro, sophisticated 1920s-30s print artwork. {palette} {composition} {surface} Keep a quiet symmetrical panel for a calm open area; no typography, letters, numbers or monograms.
```

Cover instruction: Use symmetry, stepped arches/rays and one central motif; keep a calm open area panel unornamented and high contrast. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: modern neon cyberpunk, messy asymmetry, photo, 3d render, ornate Victorian floral, excessive noise, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "archivo",
    "body_font": "literata",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.8,
    "title_weight": 700,
    "title_tracking": ".04em",
    "title_line_height": 0.98,
    "title_case": "uppercase",
    "subtitle_style": "serif-italic",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": []
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `emerald-brass`, randomize `true`): `emerald-brass` = deep emerald, near-black and brass gold on cream | `sapphire-silver` = midnight sapphire, old silver and pale grey | `oxblood-gold` = oxblood burgundy, black lacquer and antique gold
- **composition** (default `stepped-arch`, randomize `true`): `stepped-arch` = a stepped Deco arch framing a calm panel | `radiant-sunburst` = a restrained geometric sunburst behind a central motif | `tower-symmetry` = a tall symmetrical tower/column composition with quiet calm open area
- **surface** (default `lacquer-foil`, randomize `true`): `lacquer-foil` = subtle lacquer sheen and restrained metallic foil accent | `reeded-glass` = soft fluted/reeded glass texture and fine print grain | `matte-deco` = matte art-deco illustration on textured cream stock

## Routes

- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- title-contrast-on-art
- no-lettering-in-art

## Evidence / references
- design-intelligence L12 reference-seeds#dark-deco
- book-interiors 01/cover-title-is-art
- design-intelligence L14 cover hierarchy

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style dark-deco-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
