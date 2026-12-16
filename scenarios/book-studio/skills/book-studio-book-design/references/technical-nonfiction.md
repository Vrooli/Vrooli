# Technical nonfiction books: process and checks

Use this reference for illustrated nonfiction, field guides, textbooks and any book where a reader could act on the facts. The 2026-12-15 operator review of *The Small Weather Book* asked for a more technical treatment with real information and no misinformation, matched to the production-ready natural-history-atlas cover direction.

## Separate the two visual languages

1. **Observational plates — raster image generation.**
   - Generate with `image-tools` and a real local image model (for example `flux-2-klein-4b`) from one consistent atlas/painterly brief across every spread.
   - Prompts carry a clear subject/scene and explicitly forbid lettering, numbers, labels and logos. Produce at the placed aspect, upscale to 300 dpi at the placed size, and run OCR/lettering checks.
   - Plates show what something looks like; they do not carry data claims or labels.
2. **Data diagrams — programmatic SVG with live text.**
   - Use the `diagram` block in `template_book.py` (source blocks of `kind: "diagram"` with `svg`, `caption`, `source`, optional `title`).
   - Compact inline SVG has live `<text>` labels (selectable/translatable), `role="img"` and `aria-label`, no scripts/external resources, and a caption + printed source line.
   - Diagrams show relationships, scales, cycles, cross-sections and tables. Keep them geometrically honest; use "simplified", "approximate" or "not to scale" where true.
   - Never use programmatic vector as a stand-in for story/picture-book scene illustration.

## Content and evidence checks

Before retaining a technical proof:

- **Source list:** add a further-reading/sources page naming the general references actually consulted (for example NOAA Education, WMO International Cloud Atlas, UK Met Office guides, NASA). Record access date. Do not reproduce third-party text/images without rights.
- **Scale and evidence note:** state plainly what the book is and is not (an introduction, not a forecasting manual); say which values are approximate and why local conditions vary.
- **Numbers and units:** prefer SI units and give familiar equivalents where helpful (for example 9.8 °C per km ≈ 5.5 °F per 1,000 ft); avoid false precision; mark standard values as standard (sea-level pressure ≈ 1013 hPa).
- **Diagrams:** every diagram has a title/caption, a source line, and labels that match the surrounding prose. Check that the diagram does not imply a fixed cloud height, cooling rate or boundary that the text contradicts.
- **Glossary and field activity:** include key terms in plain language and an observation/log activity the reader can do safely, with adult-help warnings where relevant.
- **Plates:** alt text describes the scene; no model-generated text; visual style matches the cover direction (for the atlas theme: fine ink linework, translucent watercolor, white/cream paper, restrained teal/coral/mustard/sage).
- **Theme consistency:** set `design.theme` (`natural-history-atlas`) and `design.paper`/`accent` in the source so interior page furniture, serif display, thin frames, plate borders, tables and captions match the cover. Print libel/rights review and a cold expert read remain human gates before publication.

## Review prompts

Ask a fresh reviewer to check:

- Can every factual statement be traced to a listed reference or standard definition?
- Does every diagram carry a source and caption, with live text (not baked lettering)?
- Are illustrations genuine image-generated plates matching the cover's hand, or did someone fall back to SVG shapes?
- Do text pages function as pages of a real field guide/atlas (running heads, captions, folios, plates, tables, white space) rather than a slide deck?
- Are front/back matter pages reader-facing (about the illustrations, sources, glossary) rather than internal build/provenance reports?
