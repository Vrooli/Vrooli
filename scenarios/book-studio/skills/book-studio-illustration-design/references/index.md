# Book interior illustration styles

Generated from `packages/asset-generation`. Query live data with `node packages/asset-generation/bin/generation.mjs styles list --role illustration`.

Default: generate 1 candidate(s) with one drawing hand per default. 

| Style | Medium | Summary |
|---|---|---|
| [`architectural-section-illustration`](styles/architectural-section-illustration.md) — Architectural Section Illustration | either | Axonometric or sectional ink-and-wash explainer showing how a place or structure is put together. |
| [`atlas-map-illustration`](styles/atlas-map-illustration.md) — Atlas Map Illustration | either | Elegant illustrated map or atlas spread with legible landforms, restrained palette and no baked labels. |
| [`atmospheric-painterly-illustration`](styles/atmospheric-painterly-illustration.md) — Atmospheric Painterly Illustration | raster | Moody painterly scene with light, depth and restrained brushwork. |
| [`bold-flat-editorial-illustration`](styles/bold-flat-editorial-illustration.md) — Bold Flat Editorial Illustration | either | Confident flat editorial illustration with clear shapes, purposeful colour and clean negative space for explainer spreads. |
| [`botanical-field-journal-illustration`](styles/botanical-field-journal-illustration.md) — Botanical Field-Journal Illustration | raster | Ink-and-wash field-journal studies with fresh natural observation and generous paper margin. |
| [`botanical-watercolor-plate`](styles/botanical-watercolor-plate.md) — Botanical Watercolor Plate | raster | Luminous botanical watercolor plate with precise natural detail, transparent washes and museum-paper calm. |
| [`cartographer-technical-plate`](styles/cartographer-technical-plate.md) — Cartographer / Technical Plate | vector | Precise maps, diagrams and technical plates built with deterministic line hierarchy. |
| [`clean-workbook-diagram-illustration`](styles/clean-workbook-diagram-illustration.md) — Clean Workbook Diagram Illustration | raster | Clear instructional spot art and gentle diagrams with bold silhouettes, flat colour and open paper ground. |
| [`comic-ink-illustration`](styles/comic-ink-illustration.md) — Comic Ink Illustration | either | Graphic-novel ink panel art with spot blacks, hatching and selective spot colour. |
| [`domestic-still-life-illustration`](styles/domestic-still-life-illustration.md) — Domestic Still Life Illustration | either | Small quiet interior still life with tactile ink or pencil and soft window light. |
| [`editorial-ink-line-illustration`](styles/editorial-ink-line-illustration.md) — Editorial Ink Line Illustration | either | Fine pen-and-ink line drawings with open paper and controlled crosshatching. |
| [`engraved-botanical-plate-illustration`](styles/engraved-botanical-plate-illustration.md) — Engraved Botanical Plate | raster | Antique scientific/engraved plate with fine stipple and specimen detail. |
| [`gouache-picturebook-illustration`](styles/gouache-picturebook-illustration.md) — Gouache Picture-Book Illustration | raster | Luminous hand-painted gouache/colored-pencil spread art with tactile pigment and character warmth. |
| [`graphic-editorial-spot-illustration`](styles/graphic-editorial-spot-illustration.md) — Graphic Editorial Spot Illustration | raster | Bold limited-colour editorial spot art that clarifies an idea with visual metaphor and clean shapes. |
| [`ink-wash-narrative-illustration`](styles/ink-wash-narrative-illustration.md) — Ink Wash Narrative Illustration | raster | Atmospheric ink and wash narrative scene with expressive brushwork, quiet negative space and literary restraint. |
| [`isometric-explainer-illustration`](styles/isometric-explainer-illustration.md) — Isometric Explainer Illustration | either | Clean isometric system or cutaway illustration that makes a process or structure legible in one glance. |
| [`linocut-print-illustration`](styles/linocut-print-illustration.md) — Linocut Print Illustration | either | Bold carved relief-print illustration with limited inks and hand-made texture. |
| [`manga-ink-illustration`](styles/manga-ink-illustration.md) — Manga Ink Illustration | either | Crisp manga-style ink illustration with expressive line, graphic screentone and strong cinematic framing, no text. |
| [`midcentury-geometric-illustration`](styles/midcentury-geometric-illustration.md) — Mid-Century Geometric Illustration | either | Flat geometric cut-paper illustration with limited palette and diagram clarity. |
| [`nocturne-landscape-illustration`](styles/nocturne-landscape-illustration.md) — Nocturne Landscape Illustration | either | Quiet blue-hour landscape wash with one warm light and soft atmospheric depth. |
| [`paper-cut-collage-illustration`](styles/paper-cut-collage-illustration.md) — Paper-Cut Collage Illustration | either | Layered cut/torn paper shapes with handmade edges and graphic simplicity. |
| [`playful-mascot-illustration`](styles/playful-mascot-illustration.md) — Playful Mascot Illustration | either | Friendly expressive mascot or character moment for activities and early learning with clear silhouette and open space. |
| [`portrait-charcoal-illustration`](styles/portrait-charcoal-illustration.md) — Portrait Charcoal Illustration | raster | Expressive charcoal or graphite portrait plate with tender character observation and quiet paper ground. |
| [`printer-flourish-ornament`](styles/printer-flourish-ornament.md) — Printer's Flourish / Ornament | vector | Restrained printer's flowers, rules and chapter marks for interior furniture. |
| [`riso-zine-illustration`](styles/riso-zine-illustration.md) — Risograph Zine Illustration | raster | Playful two/three-ink riso illustration with halftone and misregistration. |
| [`soft-chalk-pastel-illustration`](styles/soft-chalk-pastel-illustration.md) — Soft Chalk & Pastel Illustration | raster | Velvety pastel and pencil texture with quiet warm light and gentle low-contrast detail. |
| [`watercolor-ink-storybook`](styles/watercolor-ink-storybook.md) — Watercolor & Ink Storybook | raster | Loose ink line with transparent watercolor washes, wet edges and airy paper. |
| [`wordless-town-map-illustration`](styles/wordless-town-map-illustration.md) — Wordless Town Map Illustration | either | Illustrated town or neighbourhood map with legible routes and landmarks but no baked labels. |

## Defaults and routes

```bash
node packages/asset-generation/bin/generation.mjs routes choose --role book-illustration
node packages/asset-generation/bin/generation.mjs compose --role illustration --title "<title>" --subject "<subject>" --book-type <type> --seed 1 --json
```
