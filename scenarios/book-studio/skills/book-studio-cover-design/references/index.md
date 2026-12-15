# Book cover styles

Generated from `packages/asset-generation`. Query live data with `node packages/asset-generation/bin/generation.mjs styles list --role cover`.

Default: generate 3 cover variants using distinct styles per default. Generate multiple complete cover directions by default using distinct styles; art route follows the style medium and tool availability, and live type is always composed separately.

| Style | Medium | Summary |
|---|---|---|
| [`botanical-herbarium-cover`](styles/botanical-herbarium-cover.md) — Botanical Herbarium Cover | raster | Antique botanical plate / pressed specimens with fine engraved linework and restrained washes. |
| [`cut-paper-collage-cover`](styles/cut-paper-collage-cover.md) — Cut-Paper Collage Cover | either | Tactile layered torn/cut paper shapes with handmade edges and limited palette. |
| [`dark-deco-cover`](styles/dark-deco-cover.md) — Dark Deco Cover | either | Jewel-toned Art Deco geometry, symmetry and restrained metallic glamour. |
| [`engraved-classic-cover`](styles/engraved-classic-cover.md) — Engraved Classic Cover | either | Fine steel-engraving / etching precision with restrained antique palette. |
| [`gouache-storybook-cover`](styles/gouache-storybook-cover.md) — Gouache Storybook Cover | raster | Luminous painted children's book cover with tactile pigment and one clear character/object. |
| [`midcentury-modern-cover`](styles/midcentury-modern-cover.md) — Mid-Century Modern Cover | either | Cut-paper geometric shapes, flat spot colours and confident negative space. |
| [`paper-cut-childrens-cover`](styles/paper-cut-childrens-cover.md) — Paper-Cut Children's Cover | either | Friendly uncluttered picture-book cover with one charming character and soft handmade shapes. |
| [`photographic-literary-cover`](styles/photographic-literary-cover.md) — Photographic Literary Cover | raster | Art-directed evocative photograph/painterly realism with cinematic quiet space. |
| [`pulp-adventure-cover`](styles/pulp-adventure-cover.md) — Pulp Adventure Cover | raster | Vintage pulpy poster energy: bold diagonal action, 3-colour print and halftone. |
| [`risograph-zine-cover`](styles/risograph-zine-cover.md) — Risograph Zine Cover | raster | Fluorescent-ish spot inks, halftone grain and joyful graphic clarity. |
| [`swiss-editorial-cover`](styles/swiss-editorial-cover.md) — Swiss Editorial Cover | either | Type-led grid discipline, restrained colour and one precise image or mark. |
| [`woodcut-folk-cover`](styles/woodcut-folk-cover.md) — Woodcut & Folk Print Cover | either | Bold carved linocut/woodblock shapes and hand-printed texture. |

## Defaults and routes

```bash
node packages/asset-generation/bin/generation.mjs routes choose --role book-cover
node packages/asset-generation/bin/generation.mjs compose --role cover --title "<title>" --subject "<subject>" --book-type <type> --seed 1 --json
```
