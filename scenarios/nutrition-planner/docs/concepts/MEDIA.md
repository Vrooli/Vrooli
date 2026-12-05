# Meals, prompts, and artwork

Nooch is a single-person local app. Meal data and user-generated artwork belong to the one local dataset; bundled artwork is part of the application and is public static media.

## Meal data and nutrition evidence

Six curated starter meals are authored in `api/internal/starter/recipes.go`. Ingredient quantities and methods are human-authored recipe content. Ingredient nutrient profiles are checked-in USDA FoodData Central SR Legacy records in `api/internal/starter/foods.csv`, expressed per 100 g and loaded as catalog revisions with their FDC IDs and source URLs. Blank source fields remain unknown. Recipe totals are estimates derived from the selected ingredient records and recipe quantities; they are not laboratory analysis or a claim that cooked yield and brand variation are exact.

Starter meals and their nutritional source records are separate: a recipe revision points to catalog revisions, so a later food correction does not silently rewrite an older recipe. User-authored meal revisions and their ingredient evidence are durable SQLite data.

### Meal source provenance

For a captured or adapted meal, preserve source evidence with the recipe revision when available: source title, canonical URL or provider ID, retrieval date, original pasted text or retained attachment reference, and rights or attribution terms. Keep each ingredient's food-source revision separate from the recipe's editorial source. A source that cannot be verified remains unknown; do not infer an author, URL, license, or date. When evidence is unavailable, the UI and exports should say so rather than imply the recipe is original or licensed. Current documentation establishes USDA provenance for bundled starter ingredient data, but does not establish complete source provenance for every starter recipe or existing captured recipe; audit those records before claiming completeness.

## Bundled meal images

The checked-in `ui/public/assets/meal-media/` directory contains fourteen WebP renditions: large and small files for six editorial starter meals, plus large and small evening artwork for Smoky bean chili. `ui/src/features/media/starterArtwork.ts` records dimensions, byte lengths, SHA-256 values, rights notes, review metadata, recipe compatibility, crop focus, and source references.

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
