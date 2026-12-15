# Integrations — Book Studio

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
| `packages/book-interiors` | shared repo data package | yes for template book rendering/checks | Book Studio engine, skill generation, Prose Studio `book_type` contract | 12 type templates + 121 critic checks + generated catalog | Named `book_interiors_*` fail-closed errors; run package generator. |
| `packages/design-fonts` | shared repo font registry | yes for book typography | Engine font resolution/embedding | Pinned font ids/files/hashes/licences | Named `book_type_font_*` errors; no fallback family. |
| Scenario Authenticator | Vrooli scenario | yes for private edition review | Book Studio sign-in and authenticated edition routes | `.vrooli/service.json` declares required `try_start`; login requests the `book-studio` resource and accepts only the `scenario-authenticator:book-studio` audience. | Private edition routes fail closed when identity cannot be verified; sign-in reports the identity service as unavailable. |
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
| `scenario-authenticator` | required; `try_start` | Verifies the audience-specific account identity for private Book Studio review. | Declared in `.vrooli/service.json`; private edition routes fail closed when identity cannot be verified. |

## Third-Party Services

| Service | Status | Reason | Contract |
|---|---|---|---|
| None yet. | not-applicable | Generated scenario has no third-party dependency. | Add when PRD/requirements require external APIs, webhooks, auth, payments, or data feeds. |

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| SQLite | `PingContext` error | `/health` returns unhealthy dependency status. | health handler tests |
| Scenario Authenticator | Identity lookup unavailable, rejected, or wrong audience | Private edition routes require a verified identity; sign-in returns an unavailable or declined response. | `api/session_test.go`; authenticated-route checks in `api/main_test.go` |

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`DATA.md`](DATA.md) — storage ownership
- [`../reference/configuration.md`](../reference/configuration.md) — environment and service manifest
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — deployment readiness
