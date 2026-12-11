import type { MealMediaRecord } from "./mealMediaInventory";

// Licensed serving-inspiration photographs. Each is reviewed for visual fit and pinned
// to the exact recipe revision it illustrates; none is presented as a photograph of the
// exact Nooch preparation. Crops and WebP renditions are packaged locally.
const thirdPartyArtwork = [
  {
    id: "lentil-cucumber-openverse-v1",
    kind: "editorial",
    src: "/assets/meal-media/lentil-cucumber-large.webp",
    contentHash: "sha256:9ddd041aa4680b6384daeef83171ec2c029c6194be36a6d55f62862e54622676",
    width: 500, height: 333,
    thumbnail: { src: "/assets/meal-media/lentil-cucumber-small.webp", contentHash: "sha256:236a8fd9d84bd13e3165a2ef1c8b81897c2d00f3c3ba15d36d3d347a5a9ac593", width: 400, height: 267 },
    source: { kind: "licensed", reference: "distelfliege, ‘lentil stew and cucumber salad’, Flickr; https://www.flickr.com/photos/7432654@N02/13927880477", rights: "CC BY 2.0 https://creativecommons.org/licenses/by/2.0/; cropped and resized; attribution required.", inspiration: true, attribution: { creator: "distelfliege", licenseLabel: "CC BY 2.0", licenseUrl: "https://creativecommons.org/licenses/by/2.0/", sourceUrl: "https://www.flickr.com/photos/7432654@N02/13927880477" } },
    approval: { status: "approved", reviewer: "Nooch editorial review", reviewedAt: "2026-12-08" },
    compatibility: { recipeId: "2068cba8-29bb-4cff-838b-785e2aea8fbb", recipeRevision: 1, appearance: "any" },
    crop: { focalPoint: { x: 0.5, y: 0.5 }, bounds: { x: 0, y: 0, width: 1, height: 1 } },
  },
  {
    id: "apple-chia-oats-openverse-v1",
    kind: "editorial",
    src: "/assets/meal-media/apple-chia-oats-large.webp",
    contentHash: "sha256:fc06b81960feb3cd91e39cae6c0772a6aad59f4beaed9f24d083182fffe235a3",
    width: 1000, height: 667,
    thumbnail: { src: "/assets/meal-media/apple-chia-oats-small.webp", contentHash: "sha256:4d172755e3ffd92fcd95a0d5b63467b40058ce86da3b36e5ceb2d08b904ef7c0", width: 400, height: 267 },
    source: { kind: "licensed", reference: "Sebastiaan ter Burg, ‘Overnight oats with pear, blueberries, banana and chia’, Flickr; https://www.flickr.com/photos/31013861@N00/35654289166", rights: "CC BY 2.0 https://creativecommons.org/licenses/by/2.0/; cropped and resized; attribution required.", inspiration: true, attribution: { creator: "Sebastiaan ter Burg", licenseLabel: "CC BY 2.0", licenseUrl: "https://creativecommons.org/licenses/by/2.0/", sourceUrl: "https://www.flickr.com/photos/31013861@N00/35654289166" } },
    approval: { status: "approved", reviewer: "Nooch editorial review", reviewedAt: "2026-12-08" },
    compatibility: { recipeId: "4af9d891-3f39-4bfc-9675-95cff5896b76", recipeRevision: 1, appearance: "any" },
    crop: { focalPoint: { x: 0.5, y: 0.5 }, bounds: { x: 0, y: 0, width: 1, height: 1 } },
  },
  {
    id: "chickpea-wraps-openverse-v1",
    kind: "editorial",
    src: "/assets/meal-media/chickpea-wraps-large.webp",
    contentHash: "sha256:63f162ae67f8bd791aed0ac5f7fd0ece75fbd234b69b74d2ad6fd2c79798fba9",
    width: 1000, height: 667,
    thumbnail: { src: "/assets/meal-media/chickpea-wraps-small.webp", contentHash: "sha256:24d7d73dee47fb248e8e1bfa603e4499c265c47a845f785b019773d1febb6676", width: 400, height: 267 },
    source: { kind: "licensed", reference: "twohelmetscooking, ‘Spiced chickpea and squash wraps’, Flickr; https://www.flickr.com/photos/34338566@N08/3886461955", rights: "CC BY 2.0 https://creativecommons.org/licenses/by/2.0/; cropped and resized; attribution required.", inspiration: true, attribution: { creator: "twohelmetscooking", licenseLabel: "CC BY 2.0", licenseUrl: "https://creativecommons.org/licenses/by/2.0/", sourceUrl: "https://www.flickr.com/photos/34338566@N08/3886461955" } },
    approval: { status: "approved", reviewer: "Nooch editorial review", reviewedAt: "2026-12-08" },
    compatibility: { recipeId: "f63fe50f-be25-44d8-a9b5-8ead9a77867b", recipeRevision: 1, appearance: "any" },
    crop: { focalPoint: { x: 0.5, y: 0.5 }, bounds: { x: 0, y: 0, width: 1, height: 1 } },
  },
  {
    id: "edamame-rice-openverse-v1",
    kind: "editorial",
    src: "/assets/meal-media/edamame-rice-bowl-large.webp",
    contentHash: "sha256:cb89806dc9e2bdfb47aa59ead7b3dddf4a7767683567a7277cd571c12b489881",
    width: 500, height: 333,
    thumbnail: { src: "/assets/meal-media/edamame-rice-bowl-small.webp", contentHash: "sha256:cad6373f84b9f41c0b1abbd0f8cdc94f9e3977e4abf493bbfcf73841fc7d3221", width: 400, height: 267 },
    source: { kind: "licensed", reference: "veritatem, ‘Broccoli and edamame rice bowls with citrus-miso dressing’, Flickr; https://www.flickr.com/photos/66722164@N00/40772053184", rights: "CC BY 2.0 https://creativecommons.org/licenses/by/2.0/; cropped and resized; attribution required.", inspiration: true, attribution: { creator: "veritatem", licenseLabel: "CC BY 2.0", licenseUrl: "https://creativecommons.org/licenses/by/2.0/", sourceUrl: "https://www.flickr.com/photos/66722164@N00/40772053184" } },
    approval: { status: "approved", reviewer: "Nooch editorial review", reviewedAt: "2026-12-08" },
    compatibility: { recipeId: "nooch-starter-7f854087-203a-43cb-8f88-c7b3793f1047-edamame-brown-rice-salad", recipeRevision: 4, appearance: "any" },
    crop: { focalPoint: { x: 0.5, y: 0.5 }, bounds: { x: 0, y: 0, width: 1, height: 1 } },
  },
  {
    id: "edamame-arugula-openverse-v1",
    kind: "editorial",
    src: "/assets/meal-media/edamame-arugula-large.webp",
    contentHash: "sha256:e39c868406cd988ab91b70361d3d05f2adf7142ce74d60f88388f1a64c57e51e",
    width: 768, height: 512,
    thumbnail: { src: "/assets/meal-media/edamame-arugula-small.webp", contentHash: "sha256:a29ac627a8e5907485877a444af319d616f4623a5c04c10509aa437fed08f6ea", width: 384, height: 256 },
    source: { kind: "licensed", reference: "TrishCowper, ‘Arugula and Edamame Salad’, Flickr; https://www.flickr.com/photos/94170114@N05/11077868336", rights: "CC BY 2.0 https://creativecommons.org/licenses/by/2.0/; cropped and resized; attribution required.", inspiration: true, attribution: { creator: "TrishCowper", licenseLabel: "CC BY 2.0", licenseUrl: "https://creativecommons.org/licenses/by/2.0/", sourceUrl: "https://www.flickr.com/photos/94170114@N05/11077868336" } },
    approval: { status: "approved", reviewer: "Nooch editorial review", reviewedAt: "2026-12-08" },
    compatibility: { recipeId: "811e9bb5-f1f8-451f-885b-28d0626016c1", recipeRevision: 1, appearance: "any" },
    crop: { focalPoint: { x: 0.5, y: 0.5 }, bounds: { x: 0, y: 0, width: 1, height: 1 } },
  },
] satisfies MealMediaRecord[];

export default thirdPartyArtwork;
