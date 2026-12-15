# Book type system and library

Book Studio and Prose Studio share one data-driven book-type system.

## Data owners

| Fact | Owner | Notes |
|---|---|---|
| Book type templates (12 types), 121 critic checks, generated catalog | `packages/book-interiors/` | Runtime reads `catalog/`; never read the research library. `node packages/book-interiors/bin/rules.mjs generate --check` enforces freshness. |
| Page-type geometry for template-driven rendering | `api/src/book_studio/engine/layout/book_type_pages.json` | Normalized spread rectangles keyed by template id/page-type id; add geometry when enabling a new type. |
| Reading/type presets and fonts | `api/src/book_studio/engine/data/type-presets.json` + `packages/design-fonts` | Preset rows map reading levels and template ids to licensed font ids and type metrics. |
| Printer/paper specs | `api/src/book_studio/engine/data/platforms.json`, `printers.json` | Dated, sourced rows; no vendor numbers in prose/skills. |
| Renderer/checks | `engine/template_book.py`, `engine/build_interior.py`, `engine/checks/` | Template path is spread-first; flow path remains for planners/journals/workbooks. |
| Skills | `skills/book-studio-book-design/SKILL.md` + `references/` | Judgment lives in the skill; `references/` is generated from `packages/book-interiors`. |
| Retained books and exact ratings | `~/.vrooli/data/vrooli/book-studio/editions/` | `catalog.json` and `reviews/manifest.json` are written by `book_studio.library`. |

## Query and generate

```bash
# Type templates and critic checks
node packages/book-interiors/bin/rules.mjs templates list
node packages/book-interiors/bin/rules.mjs templates get picture-book --json
node packages/book-interiors/bin/rules.mjs checks list --applies picture-book --severity blocker
node packages/book-interiors/bin/rules.mjs checks show small-picture-text-band

# Regenerate catalogs and type-specific skill references after data edits
node packages/book-interiors/bin/rules.mjs generate
node packages/book-interiors/bin/rules.mjs references generate --out scenarios/book-studio/skills/book-studio-book-design/references

# Render a template-driven book source to HTML
cd scenarios/book-studio
PYTHONPATH=api/src/book_studio/engine python3 -m template_book \
  api/src/book_studio/engine/source/template-picture-book-sample.json --html /tmp/sample.html

# Package a template-driven source through package_book (source detection -> HTML + PDF + EPUB + manifest)
PYTHONPATH=api/src/book_studio/engine python3 -m package_book \
  api/src/book_studio/engine/source/template-picture-book-sample.json \
  --version 0.1.0 --root packages --print-pdf --epub

# Compose a generated, style-driven cover wrap (licensed live type over generated art)
PYTHONPATH=api/src/book_studio/engine python3 -m cover_composer cover-spec.json --output out/cover-wrap.pdf

# Library catalog and exact verdict import
PYTHONPATH=api/src python3 -m book_studio.library \
  --store-dir ~/.vrooli/data/vrooli/book-studio/editions catalog --output docs/library/catalog.json
PYTHONPATH=api/src python3 -m book_studio.library \
  --store-dir ~/.vrooli/data/vrooli/book-studio/editions list
```

## Add a new book type or guidance

1. Add `packages/book-interiors/templates/<type>.json` (or append a check to `critic-checks.jsonl`). The package validator enforces ids, page types, sequence rules and check fields.
2. Run `node packages/book-interiors/bin/rules.mjs generate` and regenerate the skill references (command above).
3. Add a `book_type_pages.json` entry if the type renders through `template_book.py`; add a `type-presets.json` row (with `template_id`) for its reading metrics; extend `customizations/schema.json` enums if it becomes a selectable customization.
4. Add any automatic detector/threshold row to `engine/checks/rules.json` with a critic check link and a calibration pair test.
5. Run `node packages/book-interiors/bin/rules.mjs generate-prose-types --out scenarios/prose-studio/api/internal/prose/book_types.go` so Prose Studio accepts the same template id.

## Checks and calibration

- `engine/checks/composition.py` implements `composition.page_count_multiple`, `composition.small_picture_text_band`, `composition.art_share_spread_floor`, `composition.footprint_repeat`, `composition.text_contrast_on_art`, and `composition.zone_plan`.
- `api/tests/engine/test_template_book_composition.py` contains the calibration pairs: a rendered 32-page template book passes; a synthetic weak-form page fails; seeded page-count, contrast, variety and wordless defects fail closed.
- `zone_plan` enforces distinct page types, wordless spread presence, declared zones and worst-pixel contrast; `template_book.py` chooses dark/light ink from measured contrast and applies a paper wash only when required.

## Asset generation routes and style catalog

Visual assets and prose have one shared declarative route/style system in `packages/asset-generation`:

- `routes.json` declares `image-tools-ai` (default raster/painterly/photo/character art; model auto-selected from the host), `programmatic-vector` (first-class for geometric/typographic/diagram/ornament work and fallback), `live-type-composition` (always separate for titles/body/captions), `deterministic-ops` (upscale/print_prep/ocr/quality), `existing-asset`, `prose-studio` (durable book prose with typed brief/profile/export lineage) and `direct-agent-draft`, with justified defaults and fallbacks.
- `styles/cover.json` has 12 cover art styles and `styles/illustration.json` has 13 interior illustration/ornament styles. Each references `templates/design/aesthetics` records, adds role-specific composition/negative/quality instructions, form axes with option prompts, and recommends routes/presets.
- Compose multiple directions/configurations deterministically from a seed, pinning axes with `--set` and leaving the rest to the seeded RNG:
  ```bash
  node packages/asset-generation/bin/generation.mjs compose --role cover --title "<title>" --subject "<premise>" --book-type picture-book --seed 7 --json
  node packages/asset-generation/bin/generation.mjs compose --role illustration --style gouache-picturebook-illustration --title "<book>" --subject "<scene>" --placement spread --seed 42 --json
  ```
- Book Studio bridge: `PYTHONPATH=api/src/book_studio/engine python3 -m art_directions brief.json --role cover` (defaults to 3 distinct cover directions, seeded) returns the same composed prompts/routes/form data.
- Generated cover/illustration skill references live under `skills/book-studio-cover-design/references` and `skills/book-studio-illustration-design/references`; regenerate them with `references generate --role <cover|illustration> --out <dir>`.
- Template packaging through `package_book.py` detects a template source (`template_id` + `spreads`, no flow `trim`), renders with `template_book.py`, runs the composition rules on the print PDF, copies the retained art, writes `template-plan.json` and emits an EPUB 3 from the same HTML. The package manifest records the template id, plan, art hashes, composition check results and exporter versions.
- Generated cover directions: `cover_composer.py` accepts a spec with `style_id` + `art_path` (a retained PNG/JPG inside the engine root, with optional `art_sha256`). It loads the style from `packages/asset-generation/styles/cover.json`, derives a restrained palette and calm title band from the actual art, embeds licensed `packages/design-fonts` fonts as live type (never system stacks), adds a contrast-measured title wash when needed, and emits the full front/spine/back wrap plus a receipt naming style, aesthetic refs, art hash, palette, title zone, contrast and font licenses. Existing archived family recipes/hashes remain unchanged.
- Image-tools presets `book_art_cover` and `book_art_illustration` (and the legacy book-art presets) omit a hardcoded model, use auto-selection + model sampling defaults, and support the preset's declared `colour` or `1bit` `print_prep` mode. Verify the live selection with `image-tools models select text_to_image --json`.

The sample at `api/src/book_studio/engine/source/template-picture-book-sample.json` uses existing procedural placeholder PNGs (not image-tools generation); it validates layout/zone/contrast behavior only and must not be presented as a visual-quality comparison.

- Real generated proof editions: `artifacts/book-proof-a-place-out-of-the-rain-2026-12-15/index.html` (v0.3.0 picture book: 12 unique image-tools scenes, 6 cover directions including programmatic vector, `proof_audit` pass, store edition `5685eef5…`) and `artifacts/book-proof-board-book-a-place-out-of-the-rain-2026-12-15/index.html` (v0.1.0 24-page 7×7 board book, store edition `b4673ae1…`); generated sources at `api/src/book_studio/engine/source/a-place-out-of-the-rain-generated.json` and `...board-book.json`.

- Whole-book illustration plan: pass a brief with `title`, `style_id`, `cast`, and a `spreads` array of `{id, page_type, scene}` to `art_directions` (`python3 -m art_directions plan.json --role illustration --seed 21 --keep-defaults --set palette=... --output plan-out.json`). It assigns a stable per-spread seed, rejects duplicate scenes, keeps one style/form/cast lock across the book, and emits one composed direction per spread so every spread can have unique art.
- End-to-end proof audit: `PYTHONPATH=api/src/book_studio/engine python3 -m proof_audit <manifest.json> [--ocr] --covers-dir covers --fronts-dir previews/covers --require-unique-art` (also `python3 -m checks proof-audit ...`). It verifies manifest file hashes, PDF page count/font embedding/effective image dpi, composition rules, EPUB structure, unique spread art when required, optional OCR no-lettering on retained art, cover receipt linkage and cover thumbnail legibility.
