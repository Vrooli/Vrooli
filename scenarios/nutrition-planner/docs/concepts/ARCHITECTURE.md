# Architecture — Nutrition Planner

Nutrition Planner (Nooch) is a single-person local application. One install
serves one person and one active local dataset. It has no sign-in, account,
tenant, household, or workspace-selection flow. This is the product boundary
set by [D-046](../internal/DECISIONS.md#d-046--single-person-local-install).

The supported architecture is intentionally small:

```text
React UI ─────┐
              ├── Connect RPC ── Go API ── domain services and repositories ── SQLite
Go CLI ───────┘                    │
                                  ├── api-core routed DataDir blobs
                                  ├── api-core ConfigDir prompt settings
                                  └── optional adapters (image-tools, food lookup,
                                      AI Gateway through the owning adapter)
```

The API and SQLite database own durable meal, recipe, plan, profile, shopping,
cooking, intake, and artwork-job records. The UI presents those records and
keeps transient editing state. The CLI is an operator interface to the same
local API. Nutrition, eligibility, cost, and planning calculations stay in
domain code and do not depend on UI state or model output.

## Local data boundary

The application has one implicit dataset. `workspace_id` fields and the
workspace-shaped tables retained in SQLite are compatibility keys for existing
records and foreign-key integrity; they do not identify a person, establish an
authorization boundary, or create a product feature. Do not add account
authentication, tenant isolation, workspace switching, household sharing, or
commercial ownership layers.

Preserve existing local data during schema changes. Keep mutations
transactional and revision-checked, validate references within the dataset,
and keep unknown nutrition values distinct from zero. The active schema and
data-recovery contract live in [DATA.md](DATA.md); the operator's complete
backup and restore procedure lives in [RUNBOOK.md](../operations/RUNBOOK.md).

The process uses the scenario's configured SQLite path and api-core storage
roots. Recipe-import source images and generated artwork are content-addressed
in the DataDir through the routed blob adapter. Operator-edited artwork prompt
configuration is stored in ConfigDir. Full backup includes the database,
DataDir, and ConfigDir. Never put these files in the repository or treat an
app-level JSON transfer as a complete backup.

## Runtime boundaries

| Part | Responsibility |
|---|---|
| `ui/` | Accessible screens, translations, transient drafts, and calls to the local API. It does not calculate authoritative nutrition, eligibility, or cost. |
| `api/handlers/` | Connect and explicit REST edges, input validation, response mapping, and orchestration. Handlers call domain services and repositories. |
| `api/internal/<domain>/` | Domain rules, repositories, and domain-owned schema providers. Keep persistence details out of pure calculations. |
| `api/internal/modules/` | Registers schema providers and API modules at startup. |
| `cli/` | Local status and recipe operations. It does not expose account or workspace lifecycle commands. |
| `packages/proto/schemas/nutrition-planner/` | Source of truth for Connect messages and generated clients. Regenerate through the proto owner. |
| `scripts/full-backup.py` | Stopped-service full backup and restore for SQLite, DataDir, and ConfigDir. |

Optional AI and external data providers are adapters. The application remains
usable for manual meal authoring, review, planning, and export when a provider
is unconfigured or unavailable. Model output is a proposal; it does not
authorize edits or become verified nutrition data. Image generation routes
through image-tools and its AI Gateway integration; nutrition and recipe data
must retain their own provenance and review state.

## Persistence rules

- Keep each schema beside the domain that reads and writes it. Register schema
  providers in `api/internal/modules/registry.go` and initialize them through
  the API startup path.
- Use SQLite transactions for operations that update related records. Use
  revisions and idempotency keys where retries or concurrent edits could
  otherwise lose or duplicate a change.
- Store durable files through api-core storage roots. Runtime file access must
  pass through routed file storage so isolated Test Genie runs cannot write to
  the local dataset's files.
- Preserve historical references when a recipe changes. Plans and intake
  retain the revision or snapshot they used.
- Keep wire contracts in proto files. Do not maintain hand-written duplicate
  request and response shapes.
- Regenerate generated files with their owning tool; do not edit generated
  output directly.

## Verification and change ownership

Run the smallest checks that cover a change, then the relevant Test Genie
phase. For storage changes, also run `storage-manager validate scenario nutrition-planner --json`. For a schema or file-store change, verify the
isolated routed path as well as the normal local path. For meal or artwork
changes, verify review, persistence, restart behavior, and full-backup
portability where applicable.

Use [DOMAINS.md](DOMAINS.md) for current domain ownership,
[FLOWS.md](FLOWS.md) for user journeys,
[UI-ARCHITECTURE.md](UI-ARCHITECTURE.md) for presentation boundaries,
[INTEGRATIONS.md](INTEGRATIONS.md) for optional providers, and
[TESTING.md](../internal/TESTING.md) for test commands and evidence limits.

The September 2026 defect inventory and implementation baseline are historical
records in [REDESIGN_PLAN.md](../internal/REDESIGN_PLAN.md). Do not use those
snapshots as current architecture or release status.
