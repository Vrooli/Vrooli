# Integrations — Performance Health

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

These are the dependencies the real scenario composes (declared in
`.vrooli/service.json` as code lands per the implementation plan). The table was
originally written documentation-first, when nothing was wired; rows now carry
their own status. Treat a `planned` row as unverified rather than as evidence
that the upstream capability is missing — the device-control row said
`planned` for some time after both the driver-side tracer and the consumer-side
client had shipped, which is exactly the wrong signal to send a reader.

| Scenario | Status | Reason | Contract |
|---|---|---|---|
| code-facts | planned | Source of actual surfaces + UI framework for code-facts-gated tier detection (with a filesystem fallback that records a degraded reason). | `CodeFactsService.DescribeCodeFacts` over Connect. |
| device-control | wired | Device Control records the CDP trace and web vitals in a private browser process. Performance Health interprets the measurements and determines the capture tier. | [Browser capture client](../../api/internal/capture/browser_client.go) calls `CaptureService.Capture` with `CAPTURE_TYPE_PERFORMANCE`. |
| test-genie | planned | Consumes performance-health as its `Performance` phase provider (axes ① build-time + ③ Lighthouse) and runs the provider-contract scan. | shared `scenario-validation/v1 ScenarioValidationService`. |
| structure-health | planned | Relinquishes its `perf` domain — the resource-aware startup benchmark (axis ②) is re-homed here. | greenfield move; no runtime call. |
| cli-health | planned | Registers performance-health's CLI verbs into the search-hub command index for discoverability. | CLI manifest → command index. |

## Shared Packages

| Package | Used For | Contract |
|---|---|---|
| `packages/maturity-go` | Maturity-ladder validation + finding-impact → global signals. | `.vrooli/maturity.json` (provider=`performance-health`). |
| `packages/maturity-go/autofix` | Shared format-preserving readiness autofix substrate. | `FixClass`/`Candidate`/`Fixer`/`Registry`, dry-run default. |
| `packages/api-core/metrics` | `common.v1.ExecutionMetrics` resource envelope for startup measurements. | host-load-aware metrics collector. |
| `packages/vrooli-cli-go` | Typed CLI client for any `vrooli <cmd> --json` calls (e.g. scenario restart/status). | typed cliv1 contracts. |

## Third-Party Services

| Service | Status | Reason | Contract |
|---|---|---|---|
| Lighthouse CLI | wired | Performance Health launches sandboxed Chrome. Performance, best-practices and SEO thresholds are enforced. Accessibility scores are observations. Only the `experience` phase issues an accessibility verdict. | `.vrooli/lighthouse.json` declares the measured pages and thresholds. |
| Chrome | wired | Device Control handles interaction captures. Lighthouse uses a separate browser process. | An unavailable browser cannot produce a passing measurement. |

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| SQLite | `PingContext` error | `/health` returns unhealthy dependency status. | health handler tests |

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`DATA.md`](DATA.md) — storage ownership
- [`../reference/configuration.md`](../reference/configuration.md) — environment and service manifest
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — deployment readiness
