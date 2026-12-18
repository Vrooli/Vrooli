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
- Picture-book story pages read `story_text_pt` (24pt) from `book_type_pages.json` and render an arch spot on every non-wordless text page; `text_contrast_on_art` samples the unfiltered raster and dilates a text-ink mask so large display/early-reader type does not produce false background failures at glyph edges. Early-reader `S1` spreads use 40pt type on designed paper pages and `BP` spreads use a centred oval wash. The review workspace at `/review` groups editions into book concepts with featured proof covers, a version rail, tabs for Read & art / Production / Review, and a separate Quality ledger view; legacy flow concepts stay in a collapsed section until rebuilt.

## Asset generation routes and style catalog

Visual assets and prose have one shared declarative route/style system in `packages/asset-generation`:

- `routes.json` declares `image-tools-ai` (default raster/painterly/photo/character art; model auto-selected from the host), `programmatic-vector` (first-class for geometric/typographic/diagram/ornament work and fallback), `live-type-composition` (always separate for titles/body/captions), `deterministic-ops` (upscale/print_prep/ocr/quality), `existing-asset`, `prose-studio` (durable book prose with typed brief/profile/export lineage) and `direct-agent-draft`, with justified defaults and fallbacks.
- `styles/cover.json` has 28 cover art styles and `styles/illustration.json` has 28 interior illustration/ornament styles. Each references `templates/design/aesthetics` records, adds role-specific composition/negative/quality instructions, form axes with option prompts, and recommends routes/presets.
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

- Generated proof editions now live in the Book Studio **Proof library** (served by `/api/proofs` and shown in the concept view at `/concepts/:key` and `/review/:key`). Current library: 24 proofs across picture book, board book, early reader, illustrated nonfiction, exercise workbook, interactive lesson, novel, chapter book and prompt journal. Latest open-posture hillclimbs (2026-12-16): *A Place Out of the Rain* v0.9.0 (`4f0a4f03…`, 32 pp, rewritten read-aloud story, 24pt story-page type with an arch spot on every text page, 12 unique collage scenes, three consistent-cast covers), *A Place Out of the Rain — Board Book* v0.3.1 (`ae5062ab…`, 28 pp, cut-paper collage interior set, three 7×7 cover directions) and new early reader *The Very Best Puddle* v0.1.0 (`e02b6e2a…`, 32 pp, 12 unique gouache scenes, 40pt early-reader text pages with an oval balloon wash, three covers). Earlier cross-category proofs include *The Lantern Hour* (`61a7e9a1…`), *The Map in the Margins* (`8a3de94a…`), *How a Street Works* (`c1d44dff…`), *The Small Weather Book* (`b2adb8ac…`), *Clear Notes at Work* v0.3.0 + interactive variants (`9ca1603b…`, `8b00b3f5…`, `e5439eff…`) and *The Keeper of Small Rooms* (`b6fc0e69…`). Retained edition bytes live under the `editions` data-class store; derived proof previews and `index.json` live under the `proofs` cache-class store (`~/.vrooli/cache/vrooli/book-studio/proofs`) and are regenerated from retained editions. `GET /api/editions/{id}/proof/whole-book` derives a cover-first whole-book reading proof from the retained cover/interior for `/review` and `/proofs`. Each retained proof/interactive edition is automatically registered in the store `.deliverables` for portfolio weekly-report evidence (`python -m book_studio.deliverables sync` backfills idempotently).

- Whole-book illustration plan: pass a brief with `title`, `style_id`, `cast`, and a `spreads` array of `{id, page_type, scene}` to `art_directions` (`python3 -m art_directions plan.json --role illustration --seed 21 --keep-defaults --set palette=... --output plan-out.json`). It assigns a stable per-spread seed, rejects duplicate scenes, keeps one style/form/cast lock across the book, and emits one composed direction per spread so every spread can have unique art.
- End-to-end proof audit: `PYTHONPATH=api/src/book_studio/engine python3 -m proof_audit <manifest.json> [--ocr] --covers-dir covers --fronts-dir previews/covers --require-unique-art` (also `python3 -m checks proof-audit ...`). It verifies manifest file hashes, PDF page count/font embedding/effective image dpi, composition rules, EPUB structure, unique spread art when required, optional OCR no-lettering on retained art, cover receipt linkage and cover thumbnail legibility.

- Proof library rebuild from canonical retained editions: `PYTHONPATH=api/src python3 -m book_studio.proofs --proofs-dir ~/.vrooli/cache/vrooli/book-studio/proofs rebuild --store-dir ~/.vrooli/data/vrooli/book-studio/editions` reconstructs `proof.json`, covers, contact sheets, spreads and scene thumbnails after cache eviction without a temporary bundle.

## Complete proof build (project-owned orchestration)

Use the reusable proof builder instead of ad-hoc build scripts. A proof config names the template source, package version, cover specs, retained direction metadata and work directory; the builder runs the owning tools in order, retains the complete edition, ingests the `/proofs` presentation and refreshes the catalog:

```bash
cd scenarios/book-studio
PYTHONPATH=api/src python3 -m book_studio.proof_builder /path/to/proof-config.json
```

What it does:

1. Runs `package_book` (template source detection -> HTML + print PDF + EPUB, optional EPUBCheck) into a fresh immutable package.
2. Rewrites each cover spec to link the exact interior PDF and runs `cover_composer` for every cover direction (licensed live type over retained art, measured title contrast/wash, full wrap geometry).
3. Renders cover wrap/front previews, an interior contact sheet, all spread previews and scene thumbnails; retains the cover and interior direction JSON.
4. Runs `proof_audit` with file hash, page count, fonts, effective DPI, composition rules, EPUB structure, unique art, OCR no-lettering and cover receipt checks.
5. Imports the package, covers, audit/provenance and `BOOK-PROOF.md` into the edition store as an immutable edition, ingests the proof presentation into the bounded `proofs` cache store and updates `docs/library/catalog.json`.

Stored example configs for the 2026-12-15 proof corpus live under `api/src/book_studio/engine/proofs/<book-slug>/proof-config.json` with their cover specs and retained direction JSON. Proof config essentials: `book_key`, `title`, `version` (package version), `store_version`, `template_id`, `source`, `package_root`, `work_dir`, `covers: [{name, spec}]`, optional `art_directions`/`cover_directions`, `epubcheck`, `catalog_output`. The `proof_audit` and cover preview evidence remain attached to the edition so no temporary `/tmp` or research folder is needed to browse `/proofs`.

