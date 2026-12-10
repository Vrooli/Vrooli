# Meals, prompts, and artwork

Nooch is a single-person local app. Meal data and user-generated artwork belong to the one local dataset; bundled artwork is part of the application and is public static media.

## Meal data and nutrition evidence

The current source baseline contains 28 plant-tagged starter meals in `api/internal/starter/recipes.go`. Ingredient quantities and methods are human-authored recipe content. Ingredient nutrient profiles are checked-in USDA FoodData Central records in `api/internal/starter/foods.csv`, expressed per 100 g and loaded as catalog revisions with their FDC IDs and source URLs. Niacin equivalents are derived only when both USDA preformed niacin and tryptophan are reported, using 1 mg niacin equivalent per 1 mg niacin or 60 mg tryptophan per NIH ODS/Food and Nutrition Board convention. One product-specific Silk Unsweet Soymilk record is expressed per 100 ml and sourced from the manufacturer's current nutrition label. Blank source fields remain unknown. Recipe totals are estimates derived from the selected ingredient records and recipe quantities; they are not laboratory analysis or a claim that cooked yield and brand variation are exact.

The source table retains USDA SR Legacy values for phosphorus, zinc, selenium,
copper, manganese, vitamins E and K, thiamin, riboflavin, niacin,
tryptophan-derived niacin equivalents, vitamin B6, choline, and the
ALA/EPA/DHA/linoleic fatty acids when reported. USDA SR Legacy does not report
iodine for the 46 pinned USDA foods; those cells stay blank. The Silk product
row includes iodine from the current manufacturer label, but niacin-equivalent
values remain unknown for that product. That product row is specific to Silk Unsweet Soymilk;
its nutrient totals must not be reused for other brands or older cartons.
The ALA identity is FDC nutrient 1404; FDC
1278 is EPA and must not be used for ALA. Data source: [USDA FoodData Central
download datasets](https://fdc.nal.usda.gov/download-datasets/).

USDA SR Legacy FDC 170562 (`Seeds, sunflower seed kernels, dried`) supplies
the measured sunflower-seed topping in the no-cook starter rotation. The
record reports 584 kcal, 20.78 g protein, 35.17 mg alpha-tocopherol, and
55.1 mg choline per 100 g. Each two-serving starter uses 30 g total (15 g per
serving); nutrient amounts are calculated from that record, with unreported
iodine remaining unknown. The recipe specifies plain, unsalted kernels; the
USDA record reports 9 mg sodium per 100 g.

Silk label values are normalized from the manufacturer's stated 240 ml serving
to a 100 ml basis and retain the product page as source evidence. The page
reports 8 g protein, 470 mg calcium, 3 µg vitamin D, 2.4 µg vitamin B12, and
15 µg iodine per cup. Check the package before shopping because product
formulations can change: [Silk Unsweet Soymilk nutrition label](https://www.silk.com/plant-based-products/soymilk/unsweet-soymilk).

Adult reference targets use the National Academies' Dietary Reference Intake
tables and NIH Office of Dietary Supplements fact sheets. Adequate Intakes are
labelled as such in provenance; they are not presented as Estimated Average
Requirements. The daily targets are planning references for generally healthy
adults, not individualized medical prescriptions.

Starter meals and their nutritional source records are separate: a recipe revision points to catalog revisions, so a later food correction does not silently rewrite an older recipe. User-authored meal revisions and their ingredient evidence are durable SQLite data.

Bundled starter allergen evidence covers the product's common restriction keys against the listed recipe ingredients, including the legacy singular `peanut` key and the current `peanuts` key. Absence is emitted only for food IDs in the explicit mapping registry; an unmapped food yields unknown evidence, and ambiguous generic miso leaves wheat/gluten unresolved. `declared-absent-within-scope` does not establish a packaged product's label, manufacturing conditions, or cross-contact status; the recipe notes direct users to check those details. An unknown allergen key remains unknown and blocks automatic recommendation under that restriction. These assertions apply to starter copies imported from the current catalog; existing saved recipe revisions are not silently rewritten.

### Meal source provenance

For a captured or adapted meal, preserve source evidence with the recipe revision when available: source title, canonical URL or provider ID, retrieval date, original pasted text or retained attachment reference, and rights or attribution terms. Keep each ingredient's food-source revision separate from the recipe's editorial source. A source that cannot be verified remains unknown; do not infer an author, URL, license, or date. When evidence is unavailable, the UI and exports should say so rather than imply the recipe is original or licensed. Current documentation establishes USDA provenance for bundled starter ingredient data, but does not establish complete source provenance for every starter recipe or existing captured recipe; audit those records before claiming completeness.

## Bundled meal images

The checked-in `ui/public/assets/meal-media/` directory contains sixteen WebP renditions: large and small files for seven starter recipe keys, plus large and small evening artwork for Smoky bean chili. Five of the seven keys have vegan recipes; the current plant-tagged source baseline has 28 records. These candidate assets do not establish exact-revision qualification or complete vegan artwork coverage. `ui/src/features/media/starterArtwork.ts` records dimensions, byte lengths, SHA-256 values, rights notes, review metadata, recipe compatibility, crop focus, and source references.

The manifest attributes these images to OpenAI ImageGen and says they were generated for the Nooch starter catalog. The original full generation prompts, exact model/version, reference-image hashes, and per-image cost were not retained for most files. Each starter record now labels those fields `unknown` and marks provenance `historical-incomplete`; a correction identifier is retained for one tofu image. Do not infer missing provenance or represent these public bundled assets as private user photos. New curated assets should retain the exact prompt/config, model/version, date, reported cost, source/reference hashes, review, and rights basis alongside the manifest entry. Historical records can be upgraded only when verifiable source evidence is recovered.

For each new or replaced curated image, retain stable asset ID, source file hash, exact prompt or edit instructions, generator/model version if reported, generation date, reference asset hashes, reported cost (or an explicit unavailable value), rights basis, reviewer and review date, and derived rendition hashes. Existing assets with missing evidence stay marked incomplete; generic attribution to ImageGen is not a substitute for per-image evidence. The asset manifest is the record; do not rely on temporary generation jobs or external service history as the only copy.

## In-app generation

Generation is Off until the user enables it. A quote is required before acceptance; each job is separately reviewed before activation. Nooch discovers Image Tools through api-core discovery and uses its typed Connect API. The adapter pins one ready local CPU/GPU model and explicitly sets `FallbackPolicy: local_only`, `AllowByok: false`, and `AutoAcquire: false`; it rejects non-local tiers and reported nonzero cost. Nooch does not call model providers or AI Gateway directly and does not hold their credentials. Image Tools owns its own model routing. Current Nooch behavior is local-only and does not exercise paid AI Gateway generation.

The visual summary and one of four theme keys (`meal.light`, `meal.evening`, `scene.light`, `scene.evening`) form the prompt. The default theme JSON is in `api/internal/artwork/prompt_config.v1.json`. On first use, Nooch copies it to the operator config directory as `artwork-prompts.json` with owner-only permissions. The operator can edit the JSON without rebuilding the API. Unknown fields, missing themes, invalid values, and trailing documents fail closed. Every quote stores the config version and exact JSON snapshot with the job, so later edits do not alter prior prompts.

Generation provenance should remain attached to the job and resulting asset: input recipe revision, prompt/config snapshot and version, selected theme, provider/model identity and version as actually reported, generation time, reference hashes, usage/cost as reported (including unknown), review decision and reviewer/time, and output hash. Do not claim fields are complete where the provider does not return them; record unknown explicitly. Provider credentials and signed URLs are not provenance and must not be persisted in exports.

## Generated image storage and portability

Generated image bytes are stored by the shared `api-core/blobstore` filesystem implementation under the `nutrition-planner` DataDir at `artwork/sha256/<content-hash>`. SQLite stores job state, dataset/recipe references, MIME type, dimensions, and content hash. Reads remain tied to an approved/reviewable job in the active local dataset and verify the bytes against the hash. The storage directory is created with owner-only permissions and follows api-core file-root routing for isolated tests.

At startup, legacy SQLite artwork BLOBs are moved to the file store before the database reference is updated and the old BLOB is cleared. A failed write or hash check leaves the old bytes available for recovery. Migration is repeatable. Back up and restore the SQLite database and the complete scenario DataDir together; restoring only the database omits generated image files. The structured JSON data export does not include generated artwork and must report that omission. It is for supported record portability, not a complete backup. Do not label it as a complete backup.

Recipe-import source images follow the same local storage rule: SQLite retains the import job and a content-addressed key, while image bytes live in `recipe-imports/sha256/<hash>` under DataDir. Startup migrates legacy `meal_capture_imports.source_image` BLOBs by writing and reading back the file before clearing SQLite. The structured JSON transfer omits these retained source bytes; the stopped-service full backup includes them through the complete DataDir.

## Backup and portability

The complete recovery path is the stopped-service bundle created by `scripts/full-backup.py`, documented in the [runbook](../operations/RUNBOOK.md#backup-and-restore). It includes SQLite, generated and retained source-image bytes in DataDir, ConfigDir prompt edits, and per-file integrity metadata. The bundle is an ordinary unencrypted ZIP; anyone who can read it can read personal data and images. Store it securely and encrypt it separately when required. The versioned JSON transfer remains structured-data portability and does not include image bytes or operator prompt edits.

## Cross-References

- [Data and storage map](DATA.md).
- [Local operations and recovery](../operations/RUNBOOK.md).
- [Runtime configuration](../reference/configuration.md).
