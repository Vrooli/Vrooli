# Night Botanical Cover (`night-botanical-cover`)

Nocturnal botanical or landscape study in deep ink and muted moonlight, with delicate natural detail and a large calm field for live type.

Role: `cover` · medium: `raster` · book types: `illustrated-nonfiction`, `novel`, `chapter-book`, `prompt-journal`, `picture-book`, `activity-workbook` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-contour-lines` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only night botanical or landscape illustration for a book about {subject}. One quiet plant, tree or small night scene observed in moonlight, deep ink shadows, restrained glowing accents, delicate botanical detail and a large calm field. {palette} {composition} {surface} Render no lettering, labels, numerals or marks resembling text.
```

Cover instruction: Keep the night scene quiet and slightly mysterious: one clear focal specimen or small landscape, generous dark or pale calm field for live type, strong silhouette at thumbnail size. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: busy garden, many competing plants, daylight, oversaturated colour, plastic 3d, stock photo, typography, letters, numbers, logo, watermark, signature, border, words, title text

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.86,
    "title_weight": 600,
    "title_tracking": "0em",
    "title_line_height": 1,
    "title_case": "none",
    "subtitle_style": "serif-italic",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": [
    "soft-vignette",
    "film-grain"
  ]
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `ink-moon-sage`, randomize `true`): `ink-moon-sage` = deep ink blue, moonlit cream and muted sage | `night-plum-amber` = night plum, warm amber glow and soft grey-green | `slate-teal-cream` = slate blue, dark teal and pale cream
- **composition** (default `specimen-edge`, randomize `true`): `specimen-edge` = one botanical specimen rising from the lower corner with a large quiet field above | `small-landscape` = a small night landscape along the bottom third beneath a wide calm sky | `centered-silhouette` = one centered tree or plant silhouette with generous dark margin
- **surface** (default `soft-night-wash`, randomize `true`): `soft-night-wash` = soft watercolour night wash with fine ink detail and paper grain | `engraved-night` = fine engraved botanical line with dark ink and restrained glow | `painterly-grain` = painterly night pigment with subtle film grain and soft edges

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `live-type-composition` — Always for any visible title, author, subtitle, body text or caption. Art generation never renders lettering.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- thumbnail-title-legibility
- live-type-field-clear
- quiet-zone-contrast
- no-lettering-in-art

## Evidence / references
- templates/design/aesthetics surfaces-materials-finishes#surfaces-materials-finishes-contour-lines
- book-interiors 08/hero-image-budget

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style night-botanical-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
