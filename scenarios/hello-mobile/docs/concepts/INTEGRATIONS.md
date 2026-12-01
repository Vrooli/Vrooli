# Integrations — Hello Mobile

## Dependency Inventory

| Dependency | Type | Required? | Used By | Contract | Failure Behavior |
|---|---|---|---|---|---|
| SQLite | embedded storage | yes | API, persistence-backed domains | resolved by `api-core/storage` from the scenario id | API reports unhealthy if unreachable. |
| Vrooli lifecycle | local platform | yes | API, UI, CLI | `.vrooli/service.json`, Makefile targets | Scenario should be started through lifecycle commands. |

## Vrooli Resources

`.vrooli/service.json` declares no external Vrooli resources. This fixture
uses its scenario-owned SQLite database and does not require a shared resource.

| Resource | Status | Reason | Revisit Trigger |
|---|---|---|---|
| None. | not-applicable | The app uses scenario-owned SQLite; no shared resource is required. | Revisit if a scenario domain needs shared resource behavior. |

## Scenario Dependencies

| Scenario | Status | Reason | Contract |
|---|---|---|---|
| None. | not-applicable | Hello Mobile makes no scenario-to-scenario runtime call. | The app can run without another scenario. |

Browser Automation Studio and Scenario-to-Android consume Hello Mobile's
reviewed BAS fixtures under `bas/cases/mobile/`; this is a test-tooling
relationship, not a runtime dependency of the app. The fixture contract is
described in [`../../bas/README.md`](../../bas/README.md) and
[`../../PRD.md`](../../PRD.md).

## Third-Party Services

| Service | Status | Reason | Contract |
|---|---|---|---|
| None yet. | not-applicable | Generated scenario has no third-party dependency. | Add when PRD/requirements require external APIs, webhooks, auth, payments, or data feeds. |

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| SQLite | `PingContext` error | `/health` returns unhealthy dependency status. | health handler tests |

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`DATA.md`](DATA.md) — storage ownership
- [`../reference/configuration.md`](../reference/configuration.md) — environment and service manifest
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — deployment readiness
