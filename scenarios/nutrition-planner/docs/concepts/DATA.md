# Data — Nutrition Planner

> **Current direction (D-046, 2026-12-03):** “This is 100% supposed to be a single-person local install. The privacy/workspace stuff is definitely overengineered and not aligned with our intent. I've given that feedback many times and it hasn't been applied.” Nutrition Planner serves one person's local dataset. Workspace-shaped fields that remain in storage and APIs are compatibility details, not user-facing selection, identity, or privacy boundaries.

This is the current data and storage map. Keep the local dataset durable, internally consistent, migratable, and recoverable. Do not add account, household, tenant, workspace-selection, or cross-user privacy features without a changed product direction.

## Current storage

| Store | Responsibility | Location |
|---|---|---|
| SQLite (`api-core/database`) | Recipes and revisions, ingredient evidence, profile, plan, intake, inventory, receipts, settings, and artwork job metadata. | Scenario database path resolved through `api-core/storage`. |
| Local BlobStore (`api-core/blobstore`) | Generated artwork and retained recipe-import source images, addressed by SHA-256. | Scenario DataDir at `artwork/sha256/<hash>` and `recipe-imports/sha256/<hash>`. Reads/writes use api-core test file-root routing. Back up with the database. |
| Curated media | Public starter imagery and manifest metadata. | `ui/public/assets/meal-media/`, shipped with the UI. |
| Prompt settings | Operator-editable generation themes. | Scenario ConfigDir `artwork-prompts.json`; defaults are copied on first use. |
| Browser storage | Presentation preference, cooking timers, and limited offline drafts/cache. | Browser-local; not a database backup. |

The UI uses one implicit local dataset. It does not show a dataset picker, select demo data, or create another dataset. Startup opens the newest non-demo dataset by default. Older local datasets remain separate and their rows are preserved; normal application handlers cannot select them through request IDs. For recovery, an operator can stop the app, back up the full install, and set `<ConfigDir>/active-dataset.json` to bind the app to one verified existing local dataset. This is a recovery override, not an in-app selector or multi-user boundary. Remove the file and restart to return to the default dataset. Do not merge or delete conflicting profile or plan histories. No local demo mode or seed command is supported. The shared read-only demo is a separate hosted installation; Test Genie may seed synthetic fixtures only into its isolated test database.

The structured JSON transfer remains intentionally scoped and omits generated artwork bytes, retained recipe-import source images, and operator prompt edits. For full recovery, stop the scenario and use `scripts/full-backup.py` to bundle the SQLite database, scenario DataDir, and ConfigDir with a size and SHA-256 manifest. Restore validates the complete bundle before replacing the three destinations. The command is operator-triggered; it has no scheduler. See [Meals, prompts, and artwork](MEDIA.md) and the [runbook](../operations/RUNBOOK.md#backup-and-restore).

## Data ownership and invariants

Each domain owns its records inside the one local dataset. Workspace IDs and foreign keys are retained where existing schemas need them; they do not establish an authorization boundary.

| Data | Owning domain | Current storage / invariant |
|---|---|---|
| Local dataset and idempotency | Local storage / affected domain | Legacy `workspaces` and `workspace_idempotency` tables; one configured local dataset, stable retry identity. |
| Profile, setup, preferences, appearance | Profile and preferences | `profiles`; setup drafts remain separate from applied settings. |
| Diet rules and allergen evidence | Dietary rules and eligibility | Stored with profile state; preset version and expanded rules preserve the applied contract. |
| Foods, products, nutrients | Food and product catalog | `catalog_concepts`, `catalog_revisions`; referenced revisions are immutable. |
| Recipes, revisions, components | Recipe library | `recipes`, `recipe_revisions`; stable identity and immutable referenced revisions. |
| Media and scene metadata | Media and scenes | Content hash, source/rights and approval details; references must resolve locally. |
| Generation jobs and reservations | Generation | `jobs`, reservation records; reserve and settle idempotently. |
| Targets and supplements | Nutrition engine / routines | History is retained; user-defined supplement doses are not changed by planning. |
| Plans and occurrences | Planning engine | Stable occurrence identity and revision; pinned recipe revisions remain resolvable. |
| Cooking sessions and timers | Cooking sessions | Session facts and timer state remain distinct from consumption and batches. |
| Inventory, batches, purchases | Inventory and batches | Append-only events; planning reservations do not silently decrement stock. |
| Prices and shopping | Cost and shopping | Price edits create observations; manual and fulfilled quantities survive plan diffs. |
| Intake and corrections | Intake and feedback | Intake is append-only; corrections link to the event being corrected. |
| Import operations and restore checkpoints | Transfer and documents | Stage and validate before mutation; failed restore leaves prior data usable. |
| Calendar links | Calendar link | Optional external references; never authoritative for meal or intake records. |

Use decimal quantities with explicit units, preserve unknown separately from zero, pin source revisions used for calculations, and use transactions for multi-record changes. Local dates use the configured timezone; event timestamps use UTC.

## Source and media records

Food and recipe evidence must remain distinguishable. Ingredient nutrient values retain the catalog revision and source identity used in a calculation. Captured recipe content should retain available source title and URL, retrieval date, source text or attachment reference when retained, and any rights or attribution terms. Missing source facts stay explicitly unknown; importing a recipe or generating artwork must not invent provenance.

Media records should retain stable ID, content hash, type, dimensions, source and rights, review state, recipe compatibility, and generation details when known. Generated artwork bytes live in the DataDir; public curated imagery ships with the UI. Bundled imagery's historical prompt/model/cost gaps are documented in [MEDIA.md](MEDIA.md).

## Import, export, backup, and restore

The current transfer envelope uses namespaced `daily.recipes` and `daily.workspace` formats with independent schema versions. The legacy names are kept for compatibility; “workspace” does not mean a selectable workspace product. Exports must list included record kinds and omissions. Secrets, provider credentials, and platform access are never exported.

Import is staged and reviewed before write. Restore validates references and limits, creates a recoverable checkpoint, and applies to the one active local dataset transactionally. It does not remap to an authorized workspace or create a second dataset. Generated assets are not recreated automatically. The current JSON export is structured transfer, not a complete media backup.

The stopped-service full-backup helper creates a ZIP containing the SQLite database, complete DataDir, and complete ConfigDir. It writes a SHA-256 and byte length for each file and validates the complete bundle before restore. The `daily.workspace` JSON remains a structured transfer format and reports omitted generated artwork, retained source images, and operator prompt edits.

## Historical architecture notes (non-normative)

Older redesign material used account/workspace ownership, per-workspace media authorization, multiple workspaces, commercial readiness, and a “Today” schema audit dated 2026-09-22. Those passages are retained only in source history or linked historical artifacts. They are superseded by D-046 and must not be used as current requirements, implementation guidance, or acceptance criteria. Existing workspace-shaped schema fields are compatibility constraints only.

## Related documents

- [Domain map](DOMAINS.md) — domain responsibilities.
- [Meals, prompts, and artwork](MEDIA.md) — nutrition and artwork provenance and storage.
- [Runbook](../operations/RUNBOOK.md) — supported backup and recovery procedure.
- [Security](../internal/SECURITY.md) — local trust boundary and safe input handling.
