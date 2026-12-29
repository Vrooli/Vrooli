# Security — Nooch

## Supported trust boundary

Nooch is a single-person local install with one implicit local dataset (decision [D-046](DECISIONS.md#d-046--single-person-local-install)). It has no login, account system, household sharing, tenant model, or cross-user privacy boundary. A caller who can reach the API can access the active local dataset. Do not expose the unauthenticated service to an untrusted network; the app does not provide remote-user authentication or authorization.

From outside it is reached only through Tunnel Manager, and Cloudflare asks for the operator's sign-in before a request arrives here ([D-048](DECISIONS.md#d-048--the-published-address-asks-for-a-sign-in)). Only `/public` is exempt. Never give this app an exception there: whoever gets past Cloudflare can read and change everything.

The API's internal workspace-shaped key is a compatibility partition, not an identity. The running server exposes one non-demo dataset and rejects other IDs. Existing extra datasets are not deleted or merged; older non-demo rows may remain inactive. Preserve the complete database before any migration or cleanup. The separate demo dataset is not returned by normal local-dataset operations.

## Sensitive data and storage

The local dataset can contain meals, food intake, dietary exclusions and allergies, nutrition targets, supplements, recipes and source notes, food prices, receipts, kitchen inventory, and generated artwork derived from a meal description. Treat the database, scenario DataDir, ConfigDir prompt file, portable exports, and browser-local drafts as personal data. The operator controls access to the machine and files.

SQLite stores structured records and artwork job metadata. Generated artwork bytes are stored in the scenario DataDir through `api-core/blobstore`; the API serves a result only for a reviewable job in the active dataset and checks its SHA-256. The structured JSON export omits generated artwork and retained recipe-import source-image bytes; it is not a complete backup. A full file backup includes SQLite, scenario DataDir, and ConfigDir; follow [the runbook](../operations/RUNBOOK.md#backup-and-restore). The full-backup ZIP is unencrypted, so store it as sensitive personal data and encrypt it with an operator-controlled tool or encrypted storage if needed. Bundled meal artwork is public application content, not private user media.

## Input, providers, and secrets

- Recipe text, URLs, imported files, and model responses are untrusted data. They cannot authorize rule changes, purchases, intake, or writes; validate every proposal through normal domain rules.
- URL ingestion must retain SSRF protections, redirect validation, size limits, and timeouts.
- Escape formula-like cells in CSV exports. Bound and validate image type, dimensions, and size before storage or serving.
- Nooch does not store model-provider credentials. Credentials belong to the scenario that owns the provider route.
- In-app artwork is Off by default and currently local-only through Image Tools. Nooch requests no BYOK, automatic model acquisition, or non-local tier, and rejects reported nonzero cost. Nutrition Planner does not call AI Gateway directly for artwork; Image Tools owns its local-only model route. This current path does not exercise paid AI Gateway generation.
- Prompt themes are operator-editable JSON under ConfigDir. The parser rejects malformed or unsupported configuration. Each job stores the exact prompt and config snapshot used to create its quote.
- Never write meal details, receipts, food labels, secrets, or exported content to routine logs. Errors should use bounded codes and safe identifiers.

## Integrity and recovery controls

- Use transactions for multi-record changes and expected revisions for edits that can race.
- Preserve immutable recipe and catalog revisions referenced by plans, intake, and artwork jobs.
- Keep explicit zero distinct from unknown; never substitute a missing nutrient value with zero.
- Use idempotency keys for retryable effects such as imports, plan application, purchase confirmation, and intake corrections.
- Migrate existing artwork BLOBs to files only after writing and validating the content-addressed blob. Keep the SQLite source bytes if migration fails.
- Keep curated assets in source control with hashes and rights/provenance metadata. Missing or incompatible assets must use an intentional fallback.
- Back up before restore or database/schema changes. Verify row counts, schema health, generated-media hashes, and a successful scenario restart after recovery.

## Explicitly out of scope

Do not add account authentication, workspace privacy controls, cross-user data isolation, household collaboration, subscription identity, or commercial tenant controls unless the operator changes the product direction. If remote access is commissioned, define a new trust boundary and approve a platform-owned access layer before exposing the current API.
