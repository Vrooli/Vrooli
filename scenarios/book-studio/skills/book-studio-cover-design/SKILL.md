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

### Source references

Read `book-studio quality prompt --edition <id> --json`. Inspect `book_references` first. Each names the exact style, edition, retained wrap PDF and checksum. These are verified files ranked by calibrated edition evidence. Compare the treatment against your own readers. When no qualifying wrap can be opened, inspect any matching `web_references` from Web Studio. Compare the specimen at thumbnail and full size. Carry over only a specific useful decision like line rhythm or negative space. Build an independent second direction, reserve title and byline space, typeset the spine and back, and check the physical wrap. Record the style and specimen revisions actually consulted, model and route, and why each translation worked or failed. Neither a specimen nor an edition-wide score establishes a cover preference.

### Picture-book cover handoff

Put the selected front beside the first, middle and last spreads before expanding the art run. Extract observable traits from the actual image. Record the wrap hash with the interior review. For Rain the operator preferred direction 3, `paper-cut-childrens-cover`, for the tactile construction paper. Carry its scissor-cut edges, dark bob, three-button coat and amber window into `paper-cut-collage-illustration`. Keep typography and back-cover copy open for separate judgment. See [Rain comparison](../../docs/research/rain/README.md).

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
3. Generate the art for each direction through the resolved route. For image-tools book-art commands pass `--width-in`/`--height-in` for the placed front-cover box so the recipe print-preps at 300 dpi. For programmatic styles render at print size and run `print_prep`. For any cover where the title sits over the picture, explicitly ask the art prompt for a calm empty field in the title zone (for example a flat pale upper 45%) and choose a composition axis that supports it (`stacked-shapes`, `wide-landscape`, or equivalent); never assume a centered character will leave room for live type. Inspect the full front/wrap at reading size, not only the contact sheet, and regenerate art if the title/subtitle collides with a face, hair or high-contrast shape.
4. Compose live covers/wraps in Book Studio from the generated art: write a direction spec (`style_id`, `art_path` + `art_sha256`, title/subtitle/author/promise, reading level, trim/paper, interior_pdf) and run `python3 -m cover_composer spec.json --output out/cover.pdf`. The composer loads the shared style, derives palette/title zone from the art, measures contrast, embeds licensed `packages/design-fonts` fonts as live type, builds front/spine/back, and records style/art/font/zone provenance in the receipt. Never bake title/author text into art.
5. Judge all variants at 100 px and 160 px tall (thumbnail/OCR/x-height), blur 8/20 px, phone width, full size, and spine/collection context. Do the swap test for genericness. Check quiet-zone contrast on the final art, focal hierarchy, no filler slogans/invented marks, and genre fit. Record exact version/hash and operator rating separately; operator ratings outrank agent critiques.
6. Keep only versions that beat the last; rebuild the generator/check when anything fails, not an exported PDF. Run `python3 -m proof_audit <manifest> --covers-dir covers --fronts-dir previews/covers --ocr --require-unique-art` to verify cover receipts link the exact interior PDF, title OCR/blur thumbnail legibility passes, cover/interior art has no accidental lettering, fonts/DPI/hashes match and spread art is not reused.

### Project byline, typography and finishing

- **Author/branding is project-wide config.** Read `scenarios/book-studio/config/project.json` (`author`, `publisher`, `copyright_year`, `language`); it defaults to `Matt Halloran`. Covers, title pages, colophons and EPUB `dc:creator` use it unless a per-book source/spec explicitly overrides. Never hardcode `Vrooli Studio` or another author into prompts or specs.
- **Typography is style data.** Each cover style in `packages/asset-generation/styles/cover.json` declares `typography` (`display_font`, `body_font`, `title_layout` overlay/plinth/band, `title_zone`, `title_scale`, weight/tracking/line-height, subtitle style, byline style, optional accent rule). `cover_composer.py` reads it; improve the style record, not exported PDFs. Prefer compact overlays/plates; do not place a large opaque panel over the illustration when a compact overlay keeps the art visible.
- **Copy.** Keep subtitles short and human; avoid long "AI-slop" promise lines and duplicated kicker/subtitle wording on cover fronts. Put the fuller promise in metadata/back cover copy.
- **Finishing effects.** Styles may declare `image_effects` (for example `vintage-film`, `film-grain`, `paper-grain`, `halation`, `soft-vignette`) applied deterministically before live type; receipts record the processed art hash. Use them to match setting/period rather than presenting raw model output unchanged.

### Poster discipline and intentional imagery

- **Borrow from the poster system.** Before compositing a type-led or grid cover, read `scenarios/graphics-studio/docs/guides/poster-library.md` and `packages/video-floors/catalog/rules/poster-*.json`: safe margins, one focal peak, no headline split into a top band disconnected from the picture, max two typefaces, contrast/overlap checks. The same discipline applies to a single book cover.
- **One unambiguous subject.** A cover illustration must read as an intentional object or scene, not an AI-hallucinated shape the viewer has to decode. If a generated motif reads like a mysterious red blob, regenerate the art with a clearer, concrete still life or poster-like composition (for example a tidy navy folder with blank cards, pencil and sticky note) rather than hoping typography explains it.
- **Intentional alignment.** Use `title_align` (`left`/`right`/`center`) and custom `title_zone` rectangles deliberately: place literary titles in a calm sky field, right-align to the landscape's open side, or sit a compact plate over a quiet corner. Align the rule, subtitle and byline to the same edge; avoid a small title rule stranded under one orphan word. Judge line breaks and orphan words at final size.
- **Do not paper over art with panels.** `cover_composer.py` first tries dark/light ink on the actual zone; a panel appears only when neither passes contrast. Keep title plates compact when a style declares plinth/band, and never hide the focal subject behind a large wash.

### Record cover findings in the quality ledger

When the operator or a critic rejects a cover, record a structured finding in Book Studio (`book-studio quality add <edition-id> "<defect>" --facet cover --root-cause style-data --shared-entity cover-style:<style-id>`, adding `--marks '[{"type":"cover","cover":"<slug>","region":{...}}]'` to point at the exact spot) or the `/review` view. Operator feedback can arrive as a verdict, per-aspect ratings or cover marks without text; read the mark descriptions in `book-studio quality check <edition-id>` (cover slug, box or pin as percentages of the cover image, crop attachment) before deciding what to change. Blocker/high findings and `revise`/`reject` decisions automatically create investigation flags on related editions sharing that cover style or anchor production features (`config/quality.json` `auto_flag.flag_decisions`; `book-studio quality flags`, `flag-update ... --status resolved|dismissed`); run `book-studio quality propagate <finding-id>` for the full candidate list and confirm affected editions with `--linked-editions` (or Mark affected in `/review`). Inspect the `/review` supply-chain panel (style, route, model, seed, resolved form-axis sources, cover fonts, timeline) and the cover-first whole-book proof before deciding a fix; the composer now prints `by <author>` once on the back cover when author and publisher are the same. Before rebuilding a cover style, run `book-studio quality check <edition-id>` to see shared cover-style risks from other books; use `book-studio quality causes` to see the shared cover-style cause and its affected editions, and `book-studio quality verify <finding-id>` after building the fix edition to inspect the exact snapshot diff and audit/blocker evidence before marking the finding verified. Prefer `open` or `adaptive` guidance posture and log deliberate departures in the proof config rather than silently bypassing the style data; update the style/composer/check owner and verify a new exact edition.

### Anti-patterns

| Anti-pattern | Why it fails | Better |
|---|---|---|
| Hardcoding `juggernaut-xl-v9` or another old checkpoint in a cover prompt | Ignores the installed/recommended model and hardware fit | Use preset `model:auto`; check `image-tools models select text_to_image --json` |
| Letting the image model draw title/author text | Wrong spelling, unreadable at thumbnail, fails preflight | No-lettering clause + live type in the cover composer |
| Generating one cover and calling it done | Loses the best direction and default multi-style search | Compose 3 distinct styles by default; compare as a set |
| Using a procedural/programmatic placeholder and calling it final art | Layout-only demo; not a quality/art comparison | Label placeholders; generate real art via the chosen route and judge exact versions |
| Accepting an ambiguous AI object because the palette matches | The 2026-12-15 review flagged the Swiss cover's red shape as likely hallucinated; viewers wonder what it is | Regenerate a clear intentional still life or poster-like composition and check the thumbnail at arm's length |
| A weak small title scale or orphan word on the final line | Makes a production-ready cover feel unresolved (Keeper landscape direction) | Tune style `title_scale`/`title_zone`/`title_align` and line breaks against the actual art, not just the CSS values |
| Letting title/subtitle overlap a character's head or diagonal motif because the stand-in contact sheet looked fine | The full wrap becomes hard to read and every page of the cover promises less than the interior (early-reader first cover pass) | Compose the quiet field into the art prompt/composition axis, check the full front at thumbnail and full size, and regenerate the art rather than shrinking type into a collision |
| Copying style numbers into prompts | Drifts from `templates/design/aesthetics` and package data | Reference style/aesthetic ids and use the composer |
