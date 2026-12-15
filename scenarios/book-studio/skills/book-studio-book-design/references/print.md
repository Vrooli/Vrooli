# Print handoff and preflight

Live data: `scenarios/book-studio/api/src/book_studio/engine/data/platforms.json`, `printers.json`, `formats.json`, `customizations/schema.json`, `checks/rules.json`, `packages/book-interiors` critic checks in the `print` layer.

## Rules that live in data, not prose

- **Trim/profile first:** choose the printer profile and trim before illustration. `platforms.json` owns bleed, trim catalogue, margin bands by page count, gutter, spine factors by paper, minimum font size, barcode box, TAC limit, PDF standard and safe zone, each dated with a source. `printers.json` owns IngramSpark/Mixam rows. Do not hardcode vendor numbers in templates, prompts or skills.
- **Interior geometry:** page = trim + bleed on outside/top/bottom (never gutter); margins come from the profile's page-count band; a higher gutter clearance (0.5 in default) is applied independently; total pages respect the printer/offset signature multiple with an explicit blank-page plan. Never hide padding.
- **Art:** 300 dpi minimum at placed size including bleed; compute placed size from the actual page/box; verify image bounds, ink coverage, source hash and rights. Bleed art must reach the bleed box; no stretching.
- **Type:** use licensed fonts from `packages/design-fonts`, embed them, and make requested family ≠ embedded family a hard failure. Minimum print type comes from the profile. Check fonts with `pdffonts`/`checks/fonts.py`.
- **Covers:** vector panels with live type/embedded fonts; art through bleed; spine width from final page count/paper; spine type only at the platform threshold; ISBN EAN-13 from 12 digits; safe zone at least the stricter platform requirement (0.25 in when dual-platform). Keep barcode clear.
- **Colour/output:** output intent/CMYK/TAC/PDF-X per printer profile; KDP vs IngramSpark rules differ, so choose the profile row rather than one global rule. Colour-managed conversion must keep 100% K text K-only where required.

## Preflight order

Run the engine preflight before judging design; fix blockers first, then warnings:

1. `pdf.trim_geometry`, `pdf.text_geometry`, `pdf.text_content`, `pdf.image_bounds`, `pdf.blank_pages`, `print.locator_folios`, `html.paged_contract`, `print.press_art`, `epub.keyboard_navigation`, `cover.wrap_geometry`, `cover.thumbnail_legibility`.
2. Composition: `composition.page_count_multiple`, `composition.small_picture_text_band`, `composition.art_share_spread_floor`, `composition.footprint_repeat`, `composition.text_contrast_on_art`, `composition.zone_plan`.
3. Use a fresh proof rendered from the exact source/hash; record the engine/font hashes, exact edition hash, and check outputs. Retain the package and receipt.

## Evidence boundary

A clean preflight proves geometry, fonts, boxes and measured contrast. It does not prove paper, ink or a physical proof; inspect a full-size physical proof when the operator authorizes a print run. Research run paths are provenance; production output and retained editions belong in Book Studio's store.
