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

- **`image-tools-ai`** — default and required route for story, character, picture-book, gouache/watercolor/cut-paper/ink/engraved and other pictorial interior illustrations. Verify the model with `image-tools models select text_to_image --json`; use a real local image-generation model (e.g. `flux-2-klein-4b`) and a consistent cast/style brief per book, then upscale/print-prep. A programmatic vector drawing is **not** an acceptable substitute for story illustration: the 2026-12-15 operator review rejected the vector *A Place Out of the Rain* interior as a significant regression even though it was technically complete. Lower-powered agents should always stay on this route for illustrations.
- **`programmatic-vector`** — only for genuine data/explainer figures, charts, labelled diagrams, maps, geometric/mid-century marks and printer's ornaments where geometry + live labels are the design. These are **not** illustrations and must not be used to replace picture-book scenes. Keep labels/captions as live text in the page/template, print a caption and source, and never put model-generated lettering inside an image. For technical books, pair raster plates (subject/scene/object) with programmatic diagrams (data/relationships) rather than asking one route to do both.
- **`deterministic-ops`** — `print_prep` (colour or 1-bit), `rasterize`/`vectorize`, `ocr`/`quality` checks; always run before placing art.
- **`live-type-composition`** — all captions/labels/text stay live in the page template; never inside the image. Inline SVG diagrams may carry live `<text>` elements and printed sources, checked as data figures separate from model art.

### Continuity across page turns

Before a full run, compare the selected cover, a close-up, a wide shot and the hardest interaction. Draw a floor plan and list what moves on each turn. Pin material, silhouette, clothing, scale, architecture, light direction and recurring objects. Use the same reference image through a supported local edit route when available. Include character traits only on beats where that character appears. Hold the batch if even one anchor fails. See the [Rain comparison and executable briefs](../../docs/research/rain/README.md).

Inspect every retained plate in sequence, then inspect facing pages at final crop. Run `proof_audit.py` on the package manifest. Copy `checks.continuity.expected` into the review's `edition`, add the selected wrap's `cover_sha256` when present and record observations keyed by spread id for cast, material and setting. Note absent characters explicitly. Mark each decision `keep` or `revise`. Run again with `--require-unique-art --continuity-review review.json` before recommending a picture book. Stop on any pending, stale or failed review. Recheck adjacent turns after any replacement. A technical pass alone leaves visual continuity open.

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
3. Generate every story/picture-book/character/scene plate with `image-tools` (local image generation), including when the cover direction is collage or paper-cut: keep the interior in a matching painterly/collage image-gen hand rather than replacing it with crude SVG shapes. For technical data figures, maps and charts use programmatic SVG with live labels and sources; for decorative ornaments use either route only when it truly matches the book's hand. Never mix unrelated styles on one spread and never let a lower-powered agent fall back to vector story art.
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
| Replacing story illustrations with programmatic vector/SVG shapes | 2026-12-15 operator review called this a significant regression; looks like clip art compared with a real image-gen picture book | Generate scene art with image-tools in a consistent cut-paper/gouache/painterly style; reserve SVG for labelled diagrams and ornaments |
| Using vector diagrams as if they were scientific evidence | Labels can be wrong or missing, and uncredited figures invite misinformation | Author data diagrams from checked sources with live labels, captions and a printed source line; keep observational plates as separate AI raster art with no lettering |
