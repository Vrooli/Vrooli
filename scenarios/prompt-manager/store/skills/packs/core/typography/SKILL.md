---
name: "typography"
description: "Choose and apply typography across interfaces, graphics, store assets and books. Use the licensed font registry and shared type roles; preserve human judgment where intent cannot be measured."
license: "CC-BY-4.0"
metadata:
  kind: skill
  schemaVersion: 1
  modes: [practice]
  tags: [design, typography, fonts]
  icon: type
  status: active
  revision: 2
  createdAt: "2026-12-11T00:00:00Z"
  updatedAt: "2026-12-11T04:32:05Z"
  requires:
    scenarios: [prompt-manager]
    commands: [prompt-manager skill read]
  origin:
    kind: authored
---

## Practice focus: Typography

Choose typography from the product's purpose and reading context, then apply the smallest shared type system that supports it across UI, marketing, graphics, store assets and books.

### Boundary

- This skill owns font and typographic decisions that require judgment.
- `packages/design-fonts` owns bundled font bytes, licence evidence and the face catalog.
- `templates/design/_base/tokens.css` owns shared type roles and values; RCL owns how those tokens reach components.
- `packages/design-floors` owns machine-checkable typography rules and their calibration pairs.
- Brand and product owners set voice and content. Keep their chosen identity when it is already specified.

### Choose the type system

1. Name the surface and reading task: interface, editorial page, marketing hero, poster, store screenshot or print page.
2. Read the brand's existing type choices first. Keep a suitable owned face.
3. For a new choice, write two or three concrete voice words and select a family from the shared font catalog. Use the catalog's licence and bundling fields; do not bundle a face unless `packages/design-fonts` verifies its local bytes and licence.
4. Start with one family. Add a second only when it differs clearly in role and shape. Use a display face only for prominent short headlines. Keep body text in a readable face with the needed glyph coverage.
5. Compare specimens at the actual sizes and text lengths. Compare x-height and letterforms, not only point size. Reject the first reflex if it does not express the chosen voice.
6. Use a serif when the brand or publication earns an editorial, luxury, heritage or literary voice. Otherwise start with a sans. Never select a face only because a trend list names it. If a face appears in the reflex list, state the concrete product reason for keeping it.

| Surface | Default choice | Add a second face when |
|---|---|---|
| Product UI | One well-tuned sans family; use mono for code-like values only | A documented brand role needs a clearly distinct display face |
| Marketing page | Body family plus a distinct display role when the hero benefits | The body stays readable and the display face changes the hierarchy |
| Poster or cover | One expressive display face plus precise supporting text | The composition needs a separate factual or technical voice |
| Store screenshot | One short headline; keep supporting text sparse and legible | The second line carries a distinct accent or message |

### Build hierarchy and rhythm

- Begin with the shared role scale in `templates/design/_base/tokens.css`; do not invent near-identical sizes. Use fewer sizes than the full scale on one surface.
- Use the 16px body role for reading text; reserve smaller sizes for labels and captions, and keep required text at or above 12px. Cap a display role at 6rem. Use fluid sizing for marketing headlines or container-bound titles; keep product roles fixed.
- Keep UI to 400/500 weights, use 600 sparingly and reserve heavier weights for one display line. Lighten regular or bold weights slightly on dark backgrounds. Keep tracking in em, close to zero for normal text, and widen it only for short uppercase labels.
- Give paragraphs a 45–75 character measure and unitless reading line-height around 1.5; dense UI may approach 1.4. Space paragraphs or indent them, never both. Put more space above a heading than below it. Snap vertical rhythm to shared spacing roles. Align mixed-size labels and values on their baseline; when a number and label stack, use the small text's line box as their gap.
- Set font smoothing once on the document root when the platform needs it. Keep kerning enabled. Use `text-box-trim` only as progressive enhancement on a block label span; check the optical result by eye.
- Size control labels to about half the control height and give them more side padding than top padding. Center them optically, not from the font box alone.
- Keep long text left aligned; align numeric columns to their place values. Use tabular figures where values change or form a column, but keep prose figures proportional unless the context calls for old-style figures.
- Use weight, contrast and spacing with size to establish hierarchy. Keep text to three or four color roles, choose the role count from the content, and do not promote every heading to the largest size.
- Prefer sentence case in interfaces. Reserve capitals for short, informative labels; set acronyms in real small caps only when the face supports them. Use bold for interface emphasis and italics for titles or prose stress, never both together.
- Use balanced wrapping for headings and natural wrapping for paragraphs. Hyphenate narrow columns only when the document has a language tag. Prevent overflow without hiding required content; keep short control labels intact, clamp card titles to two lines, and truncate filenames in the middle so extensions remain visible.
- Use real quotes, dashes, ellipses and symbols in prose. Keep a number with its unit, a shortcut's keys, and section marks with the following text using nonbreaking spaces. Hang opening quotes into the margin when the medium supports it.
- Enable kerning and use high-level font feature properties before raw feature strings. Keep superscripts out of line-height calculations. Match icon size and stroke to adjacent text, then adjust optical centering by eye.

### Style with restraint

Use one deliberate type decision per product. Do not decorate every heading with italics, tracked capitals, fake code comments, section numbers or punctuation. In posters, pair one oversized display title with a tiny factual line; keep the small type real, sparse and readable. Let a subject overlap exactly one letter only when the word remains legible. For store assets, state one benefit in one short headline and keep the supporting line subordinate. Small type over imagery must meet APCA Lc 60.

### Verify

Check the rendered specimen at the actual output size, at a narrow width, and with the intended language and number formats. Ship only the weights and language subsets used, with a metric-matched fallback and a font-display strategy that avoids layout shift. Self-host fonts instead of making an unconsented third-party request. Use the package's licensed local font bytes when the output must render deterministically or offline. Run the typography floors that apply to the surface; each floor must have a broken and clean calibration pair. Treat a visual preference as a judgment unless a stable measurement and calibration specimen establish a safe automated rule.

No known operational edge cases for standard usage.
