# Manga Ink Illustration (`manga-ink-illustration`)

Crisp manga-style ink illustration with expressive line, graphic screentone and strong cinematic framing, no text.

Role: `illustration` · medium: `either` · book types: `manga`, `comic-graphic-novel`, `webtoon`, `chapter-book` · image-tools preset: `book_art_illustration`

## Project aesthetic references
- `surfaces-materials-finishes#surfaces-materials-finishes-halftone` (from `templates/design/aesthetics`)
- `poster-looks-tested-recipes#duotone-anime` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Manga-style ink illustration for a page about {subject}. Expressive confident black ink linework, clean character expression and gesture, cinematic framing with speed lines or quiet screentone gradient, limited duotone accent, balanced white space and readable silhouette. {palette} {mood} {surface} No speech balloons, captions, sound effects, letters, numbers, logos or text-like marks.
```

Negative: speech balloon, captions, sound effect letters, excessive screentone, busy panel grid, fake text, 3d render, full colour photorealistic, typography, letters, numbers, watermark, signature, border

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **palette** (default `black-white-coral`, randomize `true`): `black-white-coral` = black ink, paper white and one coral accent | `black-white-indigo` = black ink, cool white and indigo accent | `sepia-white-rust` = warm sepia ink, cream and rust accent
- **mood** (default `quiet-expression`, randomize `true`): `quiet-expression` = quiet expressive character moment with fine line detail | `kinetic-motion` = energetic motion with clean speed lines and sweeping frame | `cinematic-wide` = cinematic wide composition with tiny figure and open sky
- **surface** (default `clean-screentone`, randomize `true`): `clean-screentone` = clean screentone dots with crisp paper white | `brush-ink` = dry brush ink texture with expressive edges | `halftone-wash` = soft halftone wash with restrained line weight

## Routes

- `image-tools-ai` — Use for painterly, photographic, gouache, collage, textured or character illustrations when image-tools is running and a text_to_image model is installed. The default AI path for lower-powered agents.
- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- quiet-zone-clear
- no-lettering-in-art
- character-consistency

## Evidence / references
- book-interiors 03/one-anchor-panel-per-page
- design-intelligence L12 poster-looks-tested-recipes#duotone-anime

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style manga-ink-illustration --title "<title>" --subject "<subject>" --seed 1 --json
```
