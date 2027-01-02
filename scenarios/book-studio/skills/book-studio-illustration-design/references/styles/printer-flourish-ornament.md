# Printer's Flourish / Ornament (`printer-flourish-ornament`)

Restrained printer's flowers, rules and chapter marks for interior furniture.

Role: `illustration` · medium: `vector` · book types: `novel`, `chapter-book`, `prompt-journal`, `illustrated-nonfiction`, `picture-book`, `exercise-workbook`, `interactive-lesson` · image-tools preset: `book_art_line_art`

## Project aesthetic references
- `historic-movements#historic-movements-arts-and-crafts-1850-1900` (from `templates/design/aesthetics`)
- `surfaces-materials-finishes#surfaces-materials-finishes-paper` (from `templates/design/aesthetics`)

## Prompt template

```text
Printer's ornament / chapter flourish for a book interior about {subject}. Restrained editorial decoration in one ink, symmetrical or gently asymmetrical botanical/geometric motif, crisp linework suitable for small print and 1-bit reproduction, generous surrounding space. {style} {motif} {weight} No lettering, numbers, signatures or borders that enclose text.
```

Negative: clutter, photo, 3d render, many colours, heavy black blob, tiny detail, lettering, text, numbers, watermark, signature, frame

## Configurable form (fix with `--set`, leave the rest to seeded RNG)

- **style** (default `classic-rule`, randomize `true`): `classic-rule` = classic letterpress rule and fleuron arrangement | `botanical-sprig` = delicate botanical sprig or leaf ornament | `geometric-mark` = geometric art-deco or mid-century divider mark
- **motif** (default `single-center`, randomize `true`): `single-center` = one small centered ornament with balanced whitespace | `corner-vignette` = a corner/edge vignette for a chapter opener | `banner-rule` = a horizontal rule with one central emblem
- **weight** (default `fine-ink`, randomize `true`): `fine-ink` = fine hairline for high-resolution print | `medium-ink` = medium-weight ink suitable for 1-bit print | `bold-mark` = bold simple mark for low-ink interiors

## Routes

- `programmatic-vector` — Use for typographic/geometric covers, ornaments/printer flourishes, maps, charts, schematics, patterns and styles whose forms are better constructed deterministically. Also the fallback when image-tools has no model.
- `deterministic-ops` — After any generated/vector art and before placing into a book: upscale, print_prep, OCR/no-lettering check, QA/duplicate checks, rasterize/vectorize when needed.

## Quality checks
- 1bit-readability
- restraint
- no-lettering-in-art

## Evidence / references
- book-interiors 09/chapter-opener-page
- design-intelligence L14 interiors typography

## Compose this style

```bash
node packages/asset-generation/bin/generation.mjs compose --role illustration --style printer-flourish-ornament --title "<title>" --subject "<subject>" --seed 1 --json
```
