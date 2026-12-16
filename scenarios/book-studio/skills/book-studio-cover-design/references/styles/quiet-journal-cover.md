# Quiet Journal Cover (`quiet-journal-cover`)

Calm tactile still-life cover with soft daylight, restrained palette and generous space for reflective live type.

Role: `cover` · medium: `raster` · book types: `prompt-journal`, `activity-workbook`, `exercise-workbook`, `novel`, `illustrated-nonfiction`, `chapter-book`, `interactive-lesson` · image-tools preset: `book_art_cover`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#botanical` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#soft-focus-screened` (from `templates/design/aesthetics`)

## Prompt template

```text
Artwork-only illustration for a book about {subject}. Quiet contemporary still-life artwork painted as a calm still life or small landscape: soft natural window light, one modest meaningful object, gentle shadow, tactile paper and matte pigment, generous breathing room and a muted sophisticated palette. {palette} {composition} {surface} Reserve a large low-detail field for open calm space; render no lettering or marks resembling text.
```

Cover instruction: Keep the image calm and slightly understated: one focal still-life object or small scene, generous negative space for calm area and author type, gentle tonal separation so both dark and light live type can be placed cleanly. This is artwork only: never draw a layout, lettering, author name, subtitle, labels or any letter-like marks.

Negative: busy desk clutter, many scattered objects, high-contrast speed lines, oversaturated colour, plastic 3d, stock-photo person, typography, letters, numbers, logo, watermark, signature, border

## Cover typography and finishing

```json
{
  "typography": {
    "display_font": "literata",
    "body_font": "literata",
    "title_layout": "overlay",
    "title_zone": "top",
    "title_scale": 0.84,
    "title_weight": 600,
    "title_tracking": "-0.01em",
    "title_line_height": 0.98,
    "title_case": "none",
    "subtitle_style": "serif-italic",
    "author_style": "byline",
    "accent_rule": true
  },
  "image_effects": []
}
```

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `oat-sage-rust`, randomize `true`): `oat-sage-rust` = oat cream, soft sage and a rust accent | `dusk-lilac-sand` = dusk lilac, warm sand and cool shadow | `ink-tea-apricot` = ink blue, tea brown and pale apricot
- **composition** (default `object-and-window`, randomize `true`): `object-and-window` = one quiet still-life object beside a soft window shadow with wide empty margins | `low-horizon` = a small low still life or landscape anchoring the bottom third below a calm sky field | `overhead-margin` = a small overhead object study tucked into one corner with generous empty paper
- **surface** (default `matte-paper`, randomize `true`): `matte-paper` = matte gouache and uncoated paper texture | `soft-pencil-wash` = soft pencil edge with a light watercolour wash | `quiet-photo` = quiet natural-light photograph with soft film grain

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
- design-intelligence L14 calm-zone cover design
- book-interiors 06/prompt-journal-cover
- design-intelligence L12 poster-looks-tested-recipes#botanical

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role cover --style quiet-journal-cover --title "<title>" --subject "<subject>" --seed 1 --json
```
