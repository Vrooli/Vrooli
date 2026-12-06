# Integrations — Vrooli Mail

This document is the canonical dependency contract for resources,
other scenarios, and third-party services used by the scenario.


Use this document to answer:

- What does the scenario depend on?
- Which dependencies are required versus optional?
- Which domain uses each dependency?
- What is the failure or degradation behavior?
- Where is the dependency declared or configured?

## Dependency Inventory

| Dependency | Type | Required? | Used By | Contract | Failure Behavior |
|---|---|---|---|---|---|
| SQLite | embedded storage | yes | API, persistence-backed domains | resolved by `api-core/storage` from the scenario id | API reports unhealthy if unreachable. |
| Vrooli lifecycle | local platform | yes | API, UI, CLI | `.vrooli/service.json`, Makefile targets | Scenario should be started through lifecycle commands. |

## Vrooli Resources

The generated template does not declare external Vrooli resources. Add
resources to `.vrooli/service.json` only when a real scenario domain
requires them.

| Resource | Status | Reason | Revisit Trigger |
|---|---|---|---|
| None yet. | not-applicable | SQLite is embedded by default. | Add when PRD/requirements demand shared resource behavior. |

## Scenario Dependencies

| Scenario | Status | Reason | Contract |
|---|---|---|---|
| integration-hub | planned | OAuth, credentials and account capability bindings. | Connection and capability contracts; no Mail-owned token store. |
| notification-hub | planned | Operator decisions and notifications for consequential proposals. | Existing decision and event contracts. |
| search-hub | planned | Federated search across authorized sources. | Account-scoped provider contract. |
| document-manager | planned | Attachment derivation with inherited access and provenance. | Document ingestion and lifecycle contracts. |
| personal-planner | planned | Accepted tasks and commitments. | Planner proposal contract; Mail does not own the calendar. |

## Third-Party Services

| Service | Status | Reason | Contract |
|---|---|---|---|
| Gmail | planned | First provider adapter and mailbox synchronization. | Google authorization through Integration Hub; account-scoped Gmail API. |

These are design dependencies, not yet implemented or declared as runtime
dependencies. Their availability and degradation behavior must be qualified
when each integration is built.

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| SQLite | `PingContext` error | `/health` returns unhealthy dependency status. | health handler tests |

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`DATA.md`](DATA.md) — storage ownership
- [`../reference/configuration.md`](../reference/configuration.md) — environment and service manifest
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — deployment readiness

### Private search federation

As of 2026-12-05, Mail has no Search Hub provider descriptor. Search Hub's
`callProviderDirect` constructs provider requests from descriptor headers and
does not attach the original caller's verified identity in that path
(`scenarios/search-hub/api/internal/routing/router.go`). A private Mail
provider needs an authenticated, account-scoped caller propagation contract
and cross-owner isolation tests before registration. Mail's current literal
search operates directly on captured, authorized account data; it is not
natural-language or federated search.
