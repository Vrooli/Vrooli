---
name: "book-studio-illustration-design"
description: "Generate book interior illustrations and ornaments from shared style recipes and routes, with page-type placement, consistent drawing hand, quiet zones and print checks."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["book", "illustration", "interior", "image-tools", "styles", "print"]
  icon: "image"
  status: "active"
  revision: 1
  createdAt: "2026-12-15T00:00:00Z"
  updatedAt: "2026-12-15T00:00:00Z"
  requires:
    scenarios: ["book-studio", "image-tools"]
    commands:
      - "node packages/asset-generation/bin/generation.mjs routes choose --role book-interior-illustration"
      - "node packages/asset-generation/bin/generation.mjs compose --role illustration"
      - "image-tools models select text_to_image --json"
      - "image-tools ai book-art-illustration"
  origin:
    kind: "authored"
---
## Practice focus: Interior illustration and ornament

Illustrations are part of the page design, not decoration pasted after layout. Use the shared style and route system so the drawing hand, subject consistency, placement, quiet zone and print prep are explicit and reviewable. Read `references/index.md` and the chosen style file.

### Route choice

Query `node packages/asset-generation/bin/generation.mjs routes choose --role book-interior-illustration`.

- **`image-tools-ai`** — default for raster/painterly/gouache/watercolor/engraved/riso/character interiors. Verify the model with `image-tools models select text_to_image --json`; presets use `model:auto` (installed recommended local model, GPU-preferred) rather than a hardcoded checkpoint. Use the durable recipe so generate → upscale → print_prep are retained with prompt/seed/model/output hash.
- **`programmatic-vector`** — first-class for printer's ornaments/flourishes, maps, diagrams, geometric/mid-century marks, charts and patterns; author SVG/HTML/three.js/C++ and render via Chrome or graphics-studio. Lower-powered agents use image-tools instead.
- **`deterministic-ops`** — `print_prep` (colour or 1-bit), `rasterize`/`vectorize`, `ocr`/`quality` checks; always run before placing art.
- **`live-type-composition`** — all captions/labels/text stay live in the page template; never inside the image.

### Workflow

1. Choose the book type template (`packages/book-interiors`) and page plan first. For each figure/plate/ornament record placement (`full-bleed` spread, `art-page`, `spot-white`, `disc`, `vignette`, `ornament`), printed box dimensions, text-zone rectangle and quiet-zone intent. Keep faces/key action away from the gutter.
2. Pick one style/route for the book's drawing hand (or deliberately vary illustrations across a book only where the template calls for different weights). Compose a candidate prompt; pin the form axes that define the book's look and leave non-narrative axes to seeded RNG:
   ```bash
   node packages/asset-generation/bin/generation.mjs compose \
     --role illustration --style gouache-picturebook-illustration \
     --title "<book>" --subject "<scene beat, cast, action, setting>" \
     --book-type picture-book --placement spread --seed <stable-figure-seed> --json
   ```
   Reuse the same cast description, palette axis and style across spreads; derive a stable per-figure seed from the figure id; generate candidates and select by count-before-keep (fingers/toes/limbs/windows/symmetry) and quiet-zone/contrast checks. For a whole book, give `art_directions` a brief whose `spreads` list carries a unique scene beat per spread; `compose_illustration_plan` rejects duplicate scenes, locks style/form/cast and assigns deterministic per-spread seeds. Run `proof_audit` afterwards with `--require-unique-art` and `--ocr` to verify art diversity and no accidental lettering.
3. For portrait/story characters, prefer `image-tools` (local image generation). For technical plates, maps, charts and geometric/folk ornaments prefer `programmatic-vector` when a capable agent is available; otherwise image-tools with the matching line/comic preset. Never mix unrelated vector styles on one page/section.
4. Generate at the placed aspect/size; run upscale → print_prep (note that 2:1 full spreads at 300 dpi may need a higher-resolution source/upscale path; verify effective dpi at placed size rather than trusting metadata). Check no lettering/text/faces-in-gutter/low-contrast art under text.
5. Place art and compose live text in Book Studio's template renderer/flow layout; verify quiet-zone worst-pixel contrast and geometry checks. Judge spreads as page turns at phone width and print size; record exact figure provenance/hash and compare candidates before keeping.

### Anti-patterns

| Anti-pattern | Why it fails | Better |
|---|---|---|
| One tiny image with text band under it on every page | Operator-named weak form; fails `small-picture-text-band` | Use the template page types and art-area rules |
| Letting text sit on busy/dark art | Unreadable; fails contrast/zone checks | Reserve quiet zone before art, measure worst-pixel contrast, add wash only if needed |
| Generating every spread in a different style | Looks like clip-art collage | One drawing hand/cast/palette per book |
| Baking labels/captions into illustrations | Wrong text, not editable/translatable | Live type only; art has no lettering |
| Hardcoding an old model or ignoring GPU selection | Slower/lower quality than available local model | `model:auto` + verify with `image-tools models select` |
| Calling a placeholder layout demo final illustration | Misrepresents visual quality | Label placeholders; generate via chosen route and judge exact outputs |
