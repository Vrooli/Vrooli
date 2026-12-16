# Book cover styles

Generated from `packages/asset-generation`. Query live data with `node packages/asset-generation/bin/generation.mjs styles list --role cover`.

Default: generate 3 cover variants using distinct styles per default. Generate multiple complete cover directions by default using distinct styles; art route follows the style medium and tool availability, and live type is always composed separately.

| Style | Medium | Summary |
|---|---|---|
| [`architectural-drawing-cover`](styles/architectural-drawing-cover.md) — Architectural Drawing Cover | either | Precise architectural ink-and-wash cover built from a sectional drawing of one place, with measured linework and open paper for live type. |
| [`bold-idea-nonfiction-cover`](styles/bold-idea-nonfiction-cover.md) — Bold Idea Nonfiction Cover | raster | Big-idea nonfiction cover built around one surprising conceptual still life or sculptural object with confident colour and open space for type. |
| [`botanical-herbarium-cover`](styles/botanical-herbarium-cover.md) — Botanical Herbarium Cover | raster | Antique botanical plate / pressed specimens with fine engraved linework and restrained washes. |
| [`bright-activity-cover`](styles/bright-activity-cover.md) — Bright Activity Cover | either | Playful activity-book cover with a bold friendly object cluster, crisp shapes and energetic optimism for children and families. |
| [`cut-paper-collage-cover`](styles/cut-paper-collage-cover.md) — Cut-Paper Collage Cover | either | Tactile layered torn/cut paper shapes with handmade edges and limited palette. |
| [`dark-deco-cover`](styles/dark-deco-cover.md) — Dark Deco Cover | either | Jewel-toned Art Deco geometry, symmetry and restrained metallic glamour. |
| [`engraved-classic-cover`](styles/engraved-classic-cover.md) — Engraved Classic Cover | either | Fine steel-engraving / etching precision with restrained antique palette. |
| [`family-adventure-cover`](styles/family-adventure-cover.md) — Family Adventure Cover | raster | Warm middle-grade adventure cover with a determined young figure in motion, sweeping landscape and inviting wonder. |
| [`gouache-storybook-cover`](styles/gouache-storybook-cover.md) — Gouache Storybook Cover | raster | Luminous painted children's book cover with tactile pigment and one clear character/object. |
| [`graphic-novel-cover`](styles/graphic-novel-cover.md) — Graphic Novel Cover | either | Dynamic graphic-novel cover with bold ink shapes, limited palette, diagonal energy and one iconic figure or moment. |
| [`letterpress-abstract-cover`](styles/letterpress-abstract-cover.md) — Letterpress Abstract Cover | either | Tactile letterpress and relief-print abstraction with two or three inks, rough paper texture and a holding field for a serif title. |
| [`literary-clothbound-cover`](styles/literary-clothbound-cover.md) — Literary Clothbound Cover | raster | Tactile clothbound-classic cover with a woven ground and one embossed emblem or landscape vignette. |
| [`literary-landscape-cover`](styles/literary-landscape-cover.md) — Literary Landscape Cover | raster | Contemporary literary fiction cover with an atmospheric landscape, a small human presence and painterly restraint. |
| [`midcentury-modern-cover`](styles/midcentury-modern-cover.md) — Mid-Century Modern Cover | either | Cut-paper geometric shapes, flat spot colours and confident negative space. |
| [`modern-workbook-cover`](styles/modern-workbook-cover.md) — Modern Workbook Cover | raster | Bright system-led educational cover with one friendly motif, confident colour blocks and an open live-type field. |
| [`mystery-thriller-cover`](styles/mystery-thriller-cover.md) — Mystery Thriller Cover | raster | Cinematic suspense cover with a single ominous detail, deep atmosphere and a knife-clean title field. |
| [`natural-history-atlas-cover`](styles/natural-history-atlas-cover.md) — Natural History Atlas Cover | raster | Modern museum-atlas cover combining a richly observed specimen or terrain plate with cartographic order. |
| [`night-botanical-cover`](styles/night-botanical-cover.md) — Night Botanical Cover | raster | Nocturnal botanical or landscape study in deep ink and muted moonlight, with delicate natural detail and a large calm field for live type. |
| [`paper-cut-childrens-cover`](styles/paper-cut-childrens-cover.md) — Paper-Cut Children's Cover | either | Friendly uncluttered picture-book cover with one charming character and soft handmade shapes. |
| [`paper-essay-cover`](styles/paper-essay-cover.md) — Paper Essay Cover | either | Minimal literary essay or poetry cover built from layered paper shapes, one quiet motif and generous open space. |
| [`photographic-literary-cover`](styles/photographic-literary-cover.md) — Photographic Literary Cover | raster | Art-directed evocative photograph/painterly realism with cinematic quiet space. |
| [`pulp-adventure-cover`](styles/pulp-adventure-cover.md) — Pulp Adventure Cover | raster | Vintage pulpy poster energy: bold diagonal action, 3-colour print and halftone. |
| [`quiet-journal-cover`](styles/quiet-journal-cover.md) — Quiet Journal Cover | raster | Calm tactile still-life cover with soft daylight, restrained palette and generous space for reflective live type. |
| [`quiet-nocturne-cover`](styles/quiet-nocturne-cover.md) — Quiet Nocturne Cover | raster | Atmospheric blue-hour scene with one lit window or lamp, deep quiet shadows and a clear title field. |
| [`risograph-zine-cover`](styles/risograph-zine-cover.md) — Risograph Zine Cover | raster | Fluorescent-ish spot inks, halftone grain and joyful graphic clarity. |
| [`science-field-guide-cover`](styles/science-field-guide-cover.md) — Science Field-Guide Cover | raster | Modern illustrated field-guide cover: one clearly observed specimen or natural system with crisp scientific confidence and open title space. |
| [`swiss-editorial-cover`](styles/swiss-editorial-cover.md) — Swiss Editorial Cover | either | Type-led grid discipline, restrained colour and one precise image or mark. |
| [`woodcut-folk-cover`](styles/woodcut-folk-cover.md) — Woodcut & Folk Print Cover | either | Bold carved linocut/woodblock shapes and hand-printed texture. |

## Defaults and routes

```bash
node packages/asset-generation/bin/generation.mjs routes choose --role book-cover
node packages/asset-generation/bin/generation.mjs compose --role cover --title "<title>" --subject "<subject>" --book-type <type> --seed 1 --json
```
