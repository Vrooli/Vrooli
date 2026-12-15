---
name: "book-studio-cover-design"
description: "Generate and judge multiple book-cover directions using the shared asset-generation styles and routes, image-tools or programmatic art, and live book typography."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["book", "cover", "art-direction", "image-tools", "styles", "print"]
  icon: "book-open"
  status: "active"
  revision: 1
  createdAt: "2026-12-15T00:00:00Z"
  updatedAt: "2026-12-15T00:00:00Z"
  requires:
    scenarios: ["book-studio", "image-tools"]
    commands:
      - "node packages/asset-generation/bin/generation.mjs routes choose --role book-cover"
      - "node packages/asset-generation/bin/generation.mjs compose --role cover"
      - "image-tools models select text_to_image --json"
      - "image-tools ai book-art-cover"
  origin:
    kind: "authored"
---
## Practice focus: Book cover design and art direction

A cover is a conversion asset and the first thing a reader sees. Produce **multiple complete cover directions by default** (the shared default is 3, each using a distinct style), never a single generic comp. Read `references/index.md` and the chosen style files; they are generated from `packages/asset-generation` and reference the project's `templates/design/aesthetics` vocabulary.

### Decide the route, not just the prompt

Read the live route policy: `node packages/asset-generation/bin/generation.mjs routes choose --role book-cover`.

- **`image-tools-ai` is the default art route for raster/painterly/photographic/collage/character covers.** It uses the local model selected by `image-tools models select text_to_image --json` (on this host the installed recommended `flux-2-klein-4b` on GPU); presets use `model:auto`, so do not hardcode an old checkpoint. Verify the selected model before a run and preserve prompt/negative/seed/model/output hash.
- **`programmatic-vector` is a first-class route, not a fallback-only route.** When the style is geometric/typographic/geometric-led or the subject is an ornament/diagram/map, a capable agent may author SVG/HTML/three.js/C++ and render with Chrome or graphics-studio. It is deterministic, crisp and cheap. Lower-powered agents should stay on `image-tools-ai`.
- **`live-type-composition` is always separate.** Image generation never draws the title, author, subtitle, badges or lettering. Compose every cover's title/credits in Book Studio's cover composer with `packages/design-fonts` and the printer profile. The generated art prompt always includes a no-lettering clause.
- **`deterministic-ops` runs after art.** Use image-tools `print_prep`/`upscale`/`ocr`/`quality` and retain the receipt.

### Workflow

1. Freeze the brief: title, subtitle, author metadata, reader promise, genre/subcategory, book type (`packages/book-interiors`), trim, page count, printer profile, format and 3–5 matched current peer covers to compare.
2. Compose candidates with the configurator; pick some axes and leave others to seeded RNG:
   ```bash
   node packages/asset-generation/bin/generation.mjs compose \
     --role cover --title "<title>" --subject "<specific visual premise>" \
     --book-type picture-book --count 3 --seed 7 \
     --set palette=warm-sunset --json
   ```
   Every axis not pinned is chosen by a deterministic seeded RNG (same seed = same output). The output lists each variant's style, resolved form choices with source, prompt/negative, route/why, output geometry and the exact `image-tools` command.
3. Generate the art for each direction through the resolved route. For image-tools book-art commands pass `--width-in`/`--height-in` for the placed front-cover box so the recipe print-preps at 300 dpi. For programmatic styles render at print size and run `print_prep`.
4. Compose live covers/wraps in Book Studio from the generated art: write a direction spec (`style_id`, `art_path` + `art_sha256`, title/subtitle/author/promise, reading level, trim/paper, interior_pdf) and run `python3 -m cover_composer spec.json --output out/cover.pdf`. The composer loads the shared style, derives palette/title zone from the art, measures contrast, embeds licensed `packages/design-fonts` fonts as live type, builds front/spine/back, and records style/art/font/zone provenance in the receipt. Never bake title/author text into art.
5. Judge all variants at 100 px and 160 px tall (thumbnail/OCR/x-height), blur 8/20 px, phone width, full size, and spine/collection context. Do the swap test for genericness. Check quiet-zone contrast on the final art, focal hierarchy, no filler slogans/invented marks, and genre fit. Record exact version/hash and operator rating separately; operator ratings outrank agent critiques.
6. Keep only versions that beat the last; rebuild the generator/check when anything fails, not an exported PDF. Run `python3 -m proof_audit <manifest> --covers-dir covers --fronts-dir previews/covers --ocr --require-unique-art` to verify cover receipts link the exact interior PDF, title OCR/blur thumbnail legibility passes, cover/interior art has no accidental lettering, fonts/DPI/hashes match and spread art is not reused.

### Anti-patterns

| Anti-pattern | Why it fails | Better |
|---|---|---|
| Hardcoding `juggernaut-xl-v9` or another old checkpoint in a cover prompt | Ignores the installed/recommended model and hardware fit | Use preset `model:auto`; check `image-tools models select text_to_image --json` |
| Letting the image model draw title/author text | Wrong spelling, unreadable at thumbnail, fails preflight | No-lettering clause + live type in the cover composer |
| Generating one cover and calling it done | Loses the best direction and default multi-style search | Compose 3 distinct styles by default; compare as a set |
| Using a procedural/programmatic placeholder and calling it final art | Layout-only demo; not a quality/art comparison | Label placeholders; generate real art via the chosen route and judge exact versions |
| Copying style numbers into prompts | Drifts from `templates/design/aesthetics` and package data | Reference style/aesthetic ids and use the composer |
