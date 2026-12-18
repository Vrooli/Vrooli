# Integrations — Decentralized Deploy

## Purpose Of This Document

This is the canonical contract for the scenario's resources, scenario calls,
managed host tools, and external storage services. It distinguishes local
offline deployment from the explicit public Turbo sandbox path.

## Dependency Inventory

| Dependency | Type | Required? | Used By | Contract | Failure Behavior |
|---|---|---|---|---|---|
| SQLite | embedded storage | yes | API, persistence-backed domains | resolved by `api-core/storage` from the scenario id | API reports unhealthy if unreachable. |
| Vrooli lifecycle | local platform | yes | API, UI, CLI | `.vrooli/service.json`, Makefile targets | Scenario should be started through lifecycle commands. |
| Kubo 0.43.1 | managed host tool | required for local IPFS deployment | deployment storage adapter | pinned tool manifest `internal/tools/kubo/tool.json`; isolated offline repository per operation | Fail closed if managed executable is absent or its repository ownership marker does not match. |
| Compute Manager reference | opaque caller data | required for deployment requests | deployment record | Caller supplies the reference; this service stores it without resolving it or provisioning compute. | Missing references are rejected. No compute-provider call is made by this scenario. |

## Vrooli Resources

No shared Vrooli resource is currently required. Kubo is a managed host tool,
not a shared resource. Add external resources only when a real scenario domain
requires them.

| Resource | Status | Reason | Revisit Trigger |
|---|---|---|---|
| None yet. | not-applicable | SQLite is embedded by default. | Add when PRD/requirements demand shared resource behavior. |

## Scenario Dependencies

No runtime scenario dependency is declared in `.vrooli/service.json`. In
particular, the Compute Manager reference is caller-supplied opaque data, not
a call to or lifecycle dependency on Compute Manager. Compute provider
selection and provisioning remain outside this scenario.

## Third-Party Services

| Service | Status | Reason | Contract |
|---|---|---|---|
| ar.io Turbo free testnet sandbox | Opt-in storage provider (`turbo-sandbox`) | Publishes one selected entry file to the public free sandbox and verifies retrieval. | Fixed HTTPS upload host `upload.services.ar-io.dev` and gateway `ar-io.dev`; sends one signed item of at most 5 MiB; no credential or payment header; requires matching receipt ID and `winc="0"`. The submitted content is public. The sandbox is ephemeral and remote deletion is not guaranteed. |

The API wires this adapter with the free-sandbox effect enabled; selecting
`turbo-sandbox` performs external requests. Use only synthetic, non-sensitive
content. The default `kubo` path uses a task-owned offline repository.

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| SQLite | `PingContext` error | `/health` returns unhealthy dependency status. | health handler tests |
| Kubo | Managed binary missing or repository ownership marker invalid | Fail closed; do not use or mutate the operator's default IPFS repository. | `api/internal/deployment/kubo_test.go` |
| ar.io Turbo sandbox | Free-tier info unavailable, item exceeds provider limit, upload refused/ambiguous, nonzero-cost or mismatched receipt, or retrieval mismatch | Refuse without payment or retry after an ambiguous POST. Turbo items cannot be renewed; teardown only removes local lifecycle state and does not promise remote deletion. | `api/internal/deployment/turbo_test.go` |

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`DATA.md`](DATA.md) — storage ownership
- [`../reference/configuration.md`](../reference/configuration.md) — environment and service manifest
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — deployment readiness
