# Storage Architecture Audit

## Last Updated

2026-12-09

## Current Posture

The scenario uses the lifecycle-routed SQL database. Its schema is split by
domain beneath `api/internal/` and is wired through the supported schema
registry. LPBS is now the mission's existing-production update target, so
production schema evolution is brownfield even though the repository has no
versioned migration substrate. Do not treat the analyzer's `greenfield` label
(which it derived while `maturity` was unset) as evidence that production
data is disposable or that declarative startup schemas prove compatibility.
The service manifest now declares `maturity: production`; the approved
brownfield migration substrate and a versioned migration path remain absent.

The commerce operations schema currently uses declarative-with-additive-reconcile
startup behavior. This is not a complete brownfield migration contract:
LPBS's manifest has no schema revision or migration-set identity, and the
target exposes no independently observed installed revision bound to the
predecessor and recovery release. The exact production schema state is
unknown. `api-core/database.EnsureSchemas` behavior must not be presented as
proof of candidate compatibility or rollback safety. The approved brownfield
migration substrate is not available in this scenario; do not add ad-hoc or
boot-time migration tooling to fill the gap.

## Measures Persistence Seam

Measures are read-only aggregates over authoritative domain tables. The HTTP
and measure-registry layer owns declarations, time-window validation, and
transport error handling. `api/internal/measures.SQLRepository` owns the closed
catalog of fixed count queries and their execution.

The repository accepts a measure name only; it does not expose a table-name or
arbitrary-SQL input. This preserves the static-review and injection-safety
properties while keeping persistence out of handlers. Tests assert catalog
coverage for every supported measure, and handler tests verify registry and
Connect paths produce the same aggregate.

## Validation

The new `desktoplink` domain follows the same substrate: its declarative schema
is embedded beside the repository that interprets it, and `SQLRepository` is the
only production persistence seam. The domain stores link metadata and audit
events, never LPBS website credentials or raw authorization codes.

The last completed Test Genie storage run (`20261209-125001-fea505fe`) reported
45 findings after the `aidoor.KeyStore` was changed to use request-routed
persistence. Direct SQL in handlers has been reduced from eight findings to
zero by moving persistence into domain owners. That run found captured
`*sql.DB` handles, named PostgreSQL driver imports, direct filesystem writers
and unproven file modes, an uncovered private credential file, and
unreconciled storage accountability. Its `SCHEMA_HAS_ALTER` finding was a
classification error: `api/operator-migrations/` is not embedded in startup
schema. Storage Manager now excludes that one-shot script directory from
embedded-schema checks. The live report after these analyzer and manifest
changes is pending the Storage Manager restart; no finding is waived by this
audit.

The `businessaccount` domain now follows the same per-domain substrate. Its
declarative account and membership tables live beside the repository that
interprets them; transport handlers use only the repository contract. Account
membership is the authorization boundary for desktop-link account selection,
and the default personal account is created idempotently for existing users.

## Follow-up

New desktop-link tables remain declarative additions. Any subsequent change to
existing LPBS production data must follow the approved brownfield migration
owner when available. Until then, exact installed schema/migration observation,
data continuity, and rollback compatibility remain unknown and block the
corresponding release proof. Do not add ad-hoc migration logic to the scenario.
