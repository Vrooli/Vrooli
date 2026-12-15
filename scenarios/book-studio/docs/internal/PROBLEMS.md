# Problems — Book Studio

Persistent register of known issues, tech debt, and deferred work
specific to **this** scenario. Future agents read this file to avoid
re-discovering the same constraint.

This file ships empty in newly generated scenarios. Append entries as
they appear.

## What belongs here

- **Known bugs** that are real but not yet worth fixing
- **Tech debt** — workarounds that need a real fix later
- **Deferred work** — features descoped from a phase, with the reason
- **Architecture drift** — code/docs/tests that no longer line up with
  the intended capability map or boundary model
- **Constraints discovered the hard way** that aren't visible from
  the code (e.g., "this resource needs warm-up before the first call;
  see commit X")

## What does NOT belong here

- **Generic template issues** — those go in
  [`../guides/troubleshooting.md`](../guides/troubleshooting.md)
- **Open feature requests** — track those in PRD operational targets
- **Code comments** — if the constraint is local to one file, a
  comment there is more discoverable
- **Test failures** — fix them, don't document them

## Entry template

Use this shape so entries are scannable. Append newest at the bottom.

```markdown
### YYYY-MM-DD — short title

**Symptom:** What goes wrong, observable from outside the system.

**Root cause:** What actually causes it (or "unknown" if not yet diagnosed).

**Workaround:** What to do today to keep moving.

**Real fix:** What needs to happen for this entry to be deleted.

**Owner:** Who should drive the fix (or "unassigned").

**Refs:** Code paths, related issues, prior commits.
```

## Entries

### 2026-12-15 — Template renderer demo uses procedural placeholder art, not image generation

**Symptom:** The `template-picture-book-sample.json` spread demo uses the existing Pillow-drawn moth PNGs; it demonstrates page geometry/zone placement only and is not evidence of illustration quality or a before/after art improvement.

**Root cause:** The renderer was validated with retained local fixture art before wiring generated art through `packages/asset-generation` + image-tools.

**Workaround:** Use the sample only for layout/zone/contrast regressions; generate real cover/interior art via `node packages/asset-generation/bin/generation.mjs compose ...` and `image-tools ai book-art-cover|book-art-illustration` (`--width-in`/`--height-in`) before judging any edition.

**Real fix:** Produce a real edition using image-tools art (and/or programmatic-vector styles), compose live type, run preflight/composition checks, and record exact versions/hashes for critic review.

**Owner:** Book Studio + asset-generation owner.

**Refs:** `packages/asset-generation`, `engine/source/template-picture-book-sample.json`, `artifacts/book-audit-2026-12-15/index.html`.

### 2026-12-15 — Most critic checks are data/guidance, not automatic detectors yet

**Symptom:** `packages/book-interiors` contains 121 critic checks, but only six have automatic detectors in `checks/composition.py`; checks needing face/panel detection, OCR line token analysis or vision rubrics remain judgment/data records.

**Root cause:** The package and calibration harness landed first; the remaining detectors have dependencies not yet present in this scenario (e.g., face/panel detector) or belong to the calibrated critic/vision loop.

**Workaround:** Use the automatic six for blocking preflight; run the critic loop/rubric checks for the rest and record results against exact versions.

**Real fix:** Add detectors with broken/clean calibration pairs per check where feasible; keep vision judgments in the calibrated critic loop.

**Owner:** Book Studio checks/critic owner.

**Refs:** `packages/book-interiors/critic-checks.jsonl`, `engine/checks/composition.py`, `api/tests/engine/test_template_book_composition.py`.

### 2026-12-15 — Baseline retained-rebuild test lacks legacy layout

**Symptom:** Full `python3 -m unittest discover -s api/tests` reports one error in `test_retained_rebuild.RetainedRebuildTests` (`retained edition references an unavailable renderer layout`), plus one expected failure in the reproducibility contract.

**Root cause:** The retained fixture manifest references a layout file no longer in `engine/layouts/` after the engine merge/consolidation; the baseline predates this pass.

**Workaround:** Run focused engine/composition/type-preset/prose-adapter tests; those pass.

**Real fix:** Point the retained fixture rebuild at the current layout name or keep a legacy layout reader, then rerun the full suite.

**Owner:** Book Studio renderer owner.

**Refs:** `api/src/book_studio/retained_rebuild.py`, `api/tests/test_retained_rebuild.py`.

### 2026-12-15 — Template packaging lacks bleed boxes, CMYK profile and EPUBCheck wiring

**Symptom:** `package_book.py` now packages a template source into HTML, a Chrome print PDF (one page per sheet, composition rules enforced), an EPUB 3 with assets/cover and a manifest. However the template print PDF has no printer-profile trim/bleed boxes or CMYK/PDF-X profile, and template EPUB conformance is not wired to EPUBCheck (`--epubcheck` fails closed).

**Root cause:** The template path landed via `package_book` source detection reusing template HTML; the flow path's printer-profile page-box preflight and EPUBCheck runner assume the chapters schema.

**Workaround:** Treat template PDF as a composition-checked proof; run the flow printer profile path when a vendor-specific bleed/CMYK package is required. Do not present a template EPUB as EPUBCheck-verified yet.

**Real fix:** Resolve template trim against the selected printer profile, add BleedBox/TrimBox and bleed CSS, pass the template PDF through the page-geometry preflight, and adapt `verify_epub_conformance` for the template EPUB layout.

**Owner:** Book Studio engine/package owner.

**Refs:** `engine/template_book.py`, `engine/package_book.py`, `engine/layout/book_type_pages.json`, `api/tests/engine/test_template_package.py`.


### 2026-12-15 — Cover thumbnail 20px-blur OCR threshold needs calibration

**Symptom:** With the enlarged cover title scale (14vmin), sampled cover direction v1 passes clear and 8px-blur OCR at 100 px and 160 px thumbnail heights (confidence 0.98–0.99, estimated x-height 7.0–11.5 px), but the `blur_20px` variant returns empty OCR and fails confidence/x-height gates. The 160 px blurred cover remains visibly readable to a human.

**Root cause:** `checks/cover.py` applies a normalized Gaussian blur of 20px at a 900px reference height before thumbnail resize; the OCR model (and local tesseract) cannot recover text after that blur even for large high-contrast titles. The blur20 threshold was never calibrated against a real readable cover.

**Workaround:** Run proof audits with clear + 8px blur evidence and record the extreme-blur OCR limitation explicitly; do not claim full rule pass for blur20.

**Real fix:** Calibrate the extreme-blur variant against a human-readability panel and/or lower the blur radius or relax OCR confidence for extreme blur while keeping the clear/8px gates strict.

**Owner:** Book Studio cover checks owner.

**Refs:** `api/src/book_studio/engine/checks/cover.py`, `engine/checks/rules.json`, `artifacts/book-proof-a-place-out-of-the-rain-2026-12-15/proof-audit.json`.


## Architecture Drift

Use this section for deferred findings from `architecture-lenses`.
Do not create a standalone architecture-audit report unless the work is
a migration handoff with a planned retirement path back into
`ARCHITECTURE.md`, `SEAMS.md`, or this file.

| Area | Drift | Maturity Impact | Real Fix |
|---|---|---|---|
| _None yet._ |  |  |  |

## Cross-references

- [`PROGRESS.md`](PROGRESS.md) — lifecycle log (forward-looking)
- [`SEAMS.md`](SEAMS.md) — boundary registry (load-bearing for tests)
- [`TESTING.md`](TESTING.md) — test patterns
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — generic-template issues
