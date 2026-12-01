# Integrations — Quality Health


This document names Quality Health's scenario dependencies, resource posture, and degradation behavior.

## Current service dependency declarations and integrations

`.vrooli/service.json` currently declares no scenario or resource dependencies.
The implementation has one outbound runtime scenario integration that is not
yet represented there: Code Facts supplies surface and parse-unit facts. If
Code Facts cannot be resolved or returns an RPC error, Quality Health returns a
degraded inventory rather than claiming a clean audit. This declaration gap
should be reconciled at the service-manifest owner boundary.

Test Genie is an inbound development consumer, not a Quality Health runtime
dependency: its `quality` phase calls the Quality Health provider. The dev-only
routing endpoint in `api/main.go` supports Test Genie's test database setup.
Tidiness Manager and Scenario Auditor are migration context only; Quality
Health v1 has no runtime call to either.

SQLite is embedded storage provided by the shared database package, not a
`.vrooli/service.json` resource dependency. Quality Health v1 can run statelessly
without persisted audit history. It has no external Vrooli resource or
third-party service dependency.

## Third-Party Services

None.

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| Code Facts unavailable | connection, timeout, or invalid response | `AuditQualityResponse.status = degraded` with `degraded_reason`; no clean pass. | Fake client tests. |
| Command runner timeout | timeout exceeded | command result status records timeout and finding evidence stays bounded. | Fake executor tests. |
| Autofix unsupported config | parser or shape unsupported | skip candidate with reason; no mutation in dry-run. | Temp-directory tests. |
| Test Genie provider unavailable | Quality Health cannot be resolved | Test Genie quality phase reports provider failure. | Phase 4 integration tests. |

## Cross-References

- [ARCHITECTURE.md](ARCHITECTURE.md)
- [DATA.md](DATA.md)
- [configuration.md](../reference/configuration.md)
- [DEPLOYMENT.md](../operations/DEPLOYMENT.md)
