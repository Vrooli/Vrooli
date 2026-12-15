# Book interior illustration styles

Generated from `packages/asset-generation`. Query live data with `node packages/asset-generation/bin/generation.mjs styles list --role illustration`.

Default: generate 1 candidate(s) with one drawing hand per default. 

| Style | Medium | Summary |
|---|---|---|
| [`atmospheric-painterly-illustration`](styles/atmospheric-painterly-illustration.md) — Atmospheric Painterly Illustration | raster | Moody painterly scene with light, depth and restrained brushwork. |
| [`cartographer-technical-plate`](styles/cartographer-technical-plate.md) — Cartographer / Technical Plate | vector | Precise maps, diagrams and technical plates built with deterministic line hierarchy. |
| [`comic-ink-illustration`](styles/comic-ink-illustration.md) — Comic Ink Illustration | either | Graphic-novel ink panel art with spot blacks, hatching and selective spot colour. |
| [`editorial-ink-line-illustration`](styles/editorial-ink-line-illustration.md) — Editorial Ink Line Illustration | either | Fine pen-and-ink line drawings with open paper and controlled crosshatching. |
| [`engraved-botanical-plate-illustration`](styles/engraved-botanical-plate-illustration.md) — Engraved Botanical Plate | raster | Antique scientific/engraved plate with fine stipple and specimen detail. |
| [`gouache-picturebook-illustration`](styles/gouache-picturebook-illustration.md) — Gouache Picture-Book Illustration | raster | Luminous hand-painted gouache/colored-pencil spread art with tactile pigment and character warmth. |
| [`linocut-print-illustration`](styles/linocut-print-illustration.md) — Linocut Print Illustration | either | Bold carved relief-print illustration with limited inks and hand-made texture. |
| [`midcentury-geometric-illustration`](styles/midcentury-geometric-illustration.md) — Mid-Century Geometric Illustration | either | Flat geometric cut-paper illustration with limited palette and diagram clarity. |
| [`paper-cut-collage-illustration`](styles/paper-cut-collage-illustration.md) — Paper-Cut Collage Illustration | either | Layered cut/torn paper shapes with handmade edges and graphic simplicity. |
| [`printer-flourish-ornament`](styles/printer-flourish-ornament.md) — Printer's Flourish / Ornament | vector | Restrained printer's flowers, rules and chapter marks for interior furniture. |
| [`riso-zine-illustration`](styles/riso-zine-illustration.md) — Risograph Zine Illustration | raster | Playful two/three-ink riso illustration with halftone and misregistration. |
| [`soft-chalk-pastel-illustration`](styles/soft-chalk-pastel-illustration.md) — Soft Chalk & Pastel Illustration | raster | Velvety pastel and pencil texture with quiet warm light and gentle low-contrast detail. |
| [`watercolor-ink-storybook`](styles/watercolor-ink-storybook.md) — Watercolor & Ink Storybook | raster | Loose ink line with transparent watercolor washes, wet edges and airy paper. |

## Defaults and routes

```bash
node packages/asset-generation/bin/generation.mjs routes choose --role book-illustration
node packages/asset-generation/bin/generation.mjs compose --role illustration --title "<title>" --subject "<subject>" --book-type <type> --seed 1 --json
```
