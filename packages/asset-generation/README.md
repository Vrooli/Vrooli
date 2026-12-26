# Asset Generation

Shared, data-driven answer to **how** Vrooli creates images, covers, illustrations and prose, **which route** it should use, and **why** a default was chosen.

This package does not run generation itself. It owns the declarative route policy, role-specific style catalog, seeded form/prompt composer and generated catalogs that Book Studio, image-tools, Prose Studio and their skills read.

## What lives here

| Path | Owner | Purpose |
|---|---|---|
| `routes.json` | this package | Route registry: `image-tools-ai`, `programmatic-vector`, `live-type-composition`, `interactive-web-book`, `browser-print-pdf`, `deterministic-ops`, `existing-asset`, `prose-studio`, `direct-agent-draft`; each with default-when, rationale, capability requirements, model policy, fallback, provenance and quality gates. Role defaults (`book-cover`, `book-interior-illustration`, `book-prose`, `book-interactive`) state the default variant count and route order. |
| `styles/cover.json` | this package | 28 cover art styles referencing `templates/design/aesthetics` records, with cover-specific instructions, negative prompts, form axes, image-tools preset, routes, evidence, per-style `typography` (font pairing, layout, scale, subtitle/byline treatment) and optional deterministic `image_effects` (vintage film, grain, halation, paper, vignette). |
| `styles/illustration.json` | this package | 28 interior illustration/ornament styles spanning gouache, watercolor, ink wash, linocut, editorial flat, engraving, collage, riso, pastel, comic/manga, mid-century, painterly, technical plate, atlas maps, isometric explainers, architectural sections, nocturnes, domestic still life, wordless town maps, portraits and printer's ornament. |
| `styles/interactive.json` | this package | 3 web-first interactive delivery styles (`cafe-roleplay-lesson`, `workbook-staged-writer`, `field-guide-reader`) with layout mode (`staged`/`chapters`), theme tokens, print geometry, component vocabulary, quality gates and evidence. Read by Book Studio's interactive engine; not an image prompt. |
| `schema/style.schema.json` | this package | Style contract. |
| `bin/generation.mjs` | this package | Validation, catalog generator, route/style query, seeded compose/configurator and skill-reference generator. |
| `catalog/` | generated | `styles.json`, `routes.json`, `INDEX.md`. Regenerate with `generate`; `--check` fails on drift. |

## The route options at a glance

| Route | Default for | Why / key tradeoff | Agent tier |
|---|---|---|---|
| `image-tools-ai` | Painterly, photographic, gouache, collage, textured or character art | One command, hardware-aware selection of the best installed fitting model (query `image-tools models select text_to_image --json`; on the 2026-12-15 host: `flux-2-klein-4b`, installed and recommended), durable generate → upscale → print_prep recipe, retained provenance. | any |
| `programmatic-vector` | Geometric/typographic covers, ornaments, maps, charts, patterns; fallback when no image model | Deterministic, sharp, editable, cheap; needs coding skills/Chrome or graphics-studio. | capable |
| `live-type-composition` | Every cover and every page with visible text | Always separate from art: editable live type, licensed embedded fonts, geometry/contrast/thumbnail checks; image generators never draw title/body text. | any |
| `interactive-web-book` | Educational/reader-active books needing choices, writing practice, revealable keys, figures/simulators, or a web-native edition | Web-first from structured lesson JSON + interactive style: self-contained offline HTML, direct answer routes, bounded feedback and accessible SVG; repeatable by lower-powered agents. | capable |
| `browser-print-pdf` | Print companion for an interactive/web-first book | Chromium prints the same HTML with its print CSS; controls disappear, keys and writing lines appear, trim/page count are verified. | any |
| `deterministic-ops` | Post-generation prep | image-tools `upscale`, `print_prep`, `rasterize`, `vectorize`, `ocr`, `quality`; no downloads, retained receipts. | any |
| `existing-asset` | An approved/rights-recorded input exists | Preserves exact approved art with hash-bound provenance. | any |
| `prose-studio` | Durable book prose | Typed `book-brief`, `book_type`/`template_id`, durable documents/candidates, evidence boundary, `manuscript-source/v1` export. Use pinned local profiles `book-manuscript-local` / `book-chapter-local-quality`; quality remains unverified until editorial review. | any |
| `direct-agent-draft` | Short copy or Prose Studio unavailable | Flexible, but lacks durable book gates/export unless caller supplies provenance. | capable |

## Compose a prompt form (pick some axes, leave others to seeded RNG)

```bash
# Three distinct cover directions by default; deterministic from --seed
node packages/asset-generation/bin/generation.mjs compose \
  --role cover --title "A Place Out of the Rain" \
  --subject "a child making room for a small moth" \
  --book-type picture-book --seed 7 --json

# Pin one axis and keep the rest at defaults, or let the rest randomize
node packages/asset-generation/bin/generation.mjs compose \
  --role cover --style botanical-herbarium-cover \
  --title "Field Notes" --subject "a quiet woodland" \
  --set palette=cool-apothecary --keep-defaults --json

# Choose a route / inspect the defaults
node packages/asset-generation/bin/generation.mjs routes choose --role book-cover
node packages/asset-generation/bin/generation.mjs routes choose --role book-interactive
node packages/asset-generation/bin/generation.mjs styles list --role illustration
node packages/asset-generation/bin/generation.mjs styles get gouache-picturebook-illustration --json
node packages/asset-generation/bin/generation.mjs interactive list --json
node packages/asset-generation/bin/generation.mjs interactive get cafe-roleplay-lesson
```

Interactive books default to two deliberately different variants (for example call-first vs rule-first, or two design styles) and HTML + print PDF + EPUB deliverables. Build and retain them with `cd scenarios/book-studio && PYTHONPATH=api/src python3 -m book_studio.interactive_builder <config.json>`; the authored lesson schema and engine live in Book Studio (`book_studio.engine.interactive_book`).

The compose output gives resolved form values with `set|random|default` sources, the complete prompt and negative, the chosen art route and reason, required post routes, output pixel/print geometry, seed, provenance fields, and the exact `image-tools` argv for the selected preset.

## Add a style or change a default

1. Edit `styles/cover.json` / `styles/illustration.json` or `routes.json`. Styles must reference existing `templates/design/aesthetics` records and declare every form axis option.
2. Run `node packages/asset-generation/bin/generation.mjs generate`.
3. Regenerate role skill references:
   - `node packages/asset-generation/bin/generation.mjs references generate --role cover --out scenarios/book-studio/skills/book-studio-cover-design/references`
   - `node packages/asset-generation/bin/generation.mjs references generate --role illustration --out scenarios/book-studio/skills/book-studio-illustration-design/references`
4. Run `node --test packages/asset-generation/bin/rules.test.mjs` and `generate --check`.
