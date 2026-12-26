# Cover design and judgment

Live data and checks: `packages/book-interiors` (`cover-title-in-art`, `cover-title-legibility`, `cover-concept`, `cover-genre-cue`), `engine/checks/cover.py`, `engine/checks/rules.json`, `engine/checks/cover_families.py`, and the scenario cover composer.

## What a cover must do

- State the specific book's promise at a glance and invite the reader in. One focal point: title, image, or a returning author's name. Build everything else to serve it.
- Signal the exact subcategory first, then add one deliberate twist. Compare current books in the exact subcategory; do not design from memory.
- Keep one dominant image or metaphor, one primary title, and a quiet author line. Imply mood/idea; do not illustrate every plot detail.
- Use 2–3 typefaces at most; 3–5 type sizes with the largest 6–10× the smallest; let type and art meet once (overlap/breakout or a quiet zone ≥30% of the sheet). Avoid tangents and ornamental letterforms that hurt words.
- Set all cover type live in code. Never let an image model draw the title, author, numbers, logos or watermarks. Generated art prompts end with a no-lettering clause.
- Keep the title on the calmest, lowest-detail zone with real contrast against its local ground. For children's books, simpler cover art with a character/motif that recurs inside works better than a crowd.
- No filler copy, invented endorsements, fake publisher marks, or decorative bottom slogans. Every visible word is a reader-facing promise or metadata.

## Checks and judgment

1. **Thumbnail/phone test:** render the front cover at 100 px and 160 px tall; the title must remain legible with OCR confidence, estimated x-height ≥6 px, and one dominant focal region. Run the 8 px and 20 px blur tests. `checks/cover.py` records these as `cover.thumbnail_legibility`.
2. **Type audit:** count families, sizes, weights and tracking; reject more than 2–3 families or 5 sizes, and reject tiny/condensed/hairline text that fails at thumbnail.
3. **Swap test:** swap the title/art with a different book in the same genre; if the cover still "works", it is generic. If the concept breaks, the cover is doing its job.
4. **Art and title meet once:** check the title against the actual cover art/zone, not the template preview. Use live text; check safe zones, bleed, spine threshold from the selected printer profile, and barcode clear space.
5. **Series/collection view:** check the cover as a spine and tiny collection tile, and beside 20 current subcategory covers. Confirm hierarchy survives reduction and matches the interior's promise.

## Print handoff

Use the scenario cover composer and printer profile rows. A paperback cover is one file: back + spine + front with bleed; spine width follows page count and paper; spine text only at the platform threshold; art reaches the bleed without stretching; ISBN EAN-13 is encoded from its 12 digits (check digit computed, wrong 13th rejected). Keep a single licensed font source and verify the requested family is the embedded family.

## Anti-patterns

| Anti-pattern | Why it fails | Better |
|---|---|---|
| Baking title/lettering into generated art | Wrong spelling, unreadable at thumbnail | Prompt for no lettering; typeset live |
| Bottom slogan stack / filler words | AI-slop tell, dilutes hierarchy | Remove everything not serving the promise |
| Stretched cover art to fixed 600×900 | Distortion, fails aspect check | Compose to printer trim/bleed with any aspect |
| Trusting a genre trend from memory | Style conventions move | Compare current exact-subcategory covers |
| Treating a preview/screenshot as print proof | Trim, ink and paper differ | Use printer profile, preflight, physical proof when authorized |
