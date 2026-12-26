# Atmospheric Painterly Illustration (`atmospheric-painterly-illustration`)

Moody painterly scene with light, depth and restrained brushwork.

Role: `illustration` · medium: `raster` · book types: `chapter-book`, `novel`, `illustrated-nonfiction`, `picture-book`, `prompt-journal` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `poster-look-fusions#poster-look-fusions-old-masters-oil-c-1400-1700` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-impressionist-painting` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-single-hue-landscape` (from `templates/design/aesthetics`)

## Prompt template

```text
Atmospheric painterly interior illustration for a scene about {subject}. Rich painterly brushwork, dramatic natural light and deep atmospheric perspective, restrained sophisticated palette, painterly texture and mood, clear focal area with quiet simplified space for text. {palette} {mood} {surface} No lettering, text or decorative borders.
```

Negative: flat clipart, plastic 3d, oversaturated colours, busy noisy detail, photographic copy, typography, letters, numbers, watermark, signature, frame

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `moody-umber-teal`, randomize `true`): `moody-umber-teal` = umber brown, deep teal, faded gold and warm cream | `winter-violet` = violet grey, frost blue, muted rose and pale light | `emerald-rust` = emerald, rust, ochre and deep shadow
- **mood** (default `quiet-reverie`, randomize `true`): `quiet-reverie` = quiet contemplative mood with soft atmospheric haze | `storm-drama` = stormy dramatic sky and strong light break | `warm-nostalgia` = warm nostalgic evening light and gentle haze
- **surface** (default `oil-brush`, randomize `true`): `oil-brush` = visible oil-paint brushwork and glowing glazes | `dry-brush` = dry-brush texture and layered scumbles | `impasto-soft` = soft impasto highlights with atmospheric blur

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- character-consistency

## Evidence / references
- book-interiors 08/three-weights-of-illustration
- book-interiors 07/one-hand-one-voice

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style atmospheric-painterly-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
