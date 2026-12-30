# Security — Nooch

## Supported trust boundary

Nooch has one local kitchen ([D-046](DECISIONS.md#d-046--single-person-local-install)). The owner can use that same kitchen remotely through a verified connection. Nooch has no separate family accounts or read-only guest view.

- A person on the trusted computer can open the kitchen without signing in. Browser requests must come from the same origin. A local agent presenting a verified identity needs kitchen write access. Failed credentials never become anonymous local access.
- Remote access requires the installation owner. The shared sign-in verifies an owner who typed a password. Cloudflare Access requires an explicit owner binding with `nutrition-planner:write`. A Bridge connection, read grant or forwarded host alone grants no kitchen access.
- Only the local Test Genie control client can set up or change test storage. A same-origin local browser can use that lease. The health endpoints remain available to probes. Refused kitchen requests return typed Connect errors.

From outside it is reached only through Tunnel Manager, and Cloudflare asks for the operator's sign-in before a request arrives here ([D-048](DECISIONS.md#d-048--the-published-address-asks-for-a-sign-in)). The app independently enforces the owner boundary above rather than trusting tunnel reachability. Only `/public` is exempt from the tunnel sign-in. Never give this app an exception there.

The API's internal workspace-shaped key is a compatibility partition, not an identity. The running server exposes one non-demo dataset and rejects other IDs. Existing extra datasets are not deleted or merged; older non-demo rows may remain inactive. Preserve the complete database before any migration or cleanup. The separate demo dataset is not returned by normal local-dataset operations. Local domain controls, including explicit locked meals and their planning rules, are unchanged by this access boundary.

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

Do not add an account system, workspace privacy controls, cross-user data isolation, household collaboration, subscription identity, per-user shared-write semantics, or commercial tenant controls unless the operator changes the product direction. Remote access uses the existing platform owner identity and does not add a new token, provider, or trust relationship.
