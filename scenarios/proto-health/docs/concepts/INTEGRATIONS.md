# Integrations — Proto Health

## Local and Platform Dependencies

| Dependency | Type | Required? | Used By | Contract | Failure Behavior |
|---|---|---|---|---|---|
| SQLite | embedded storage | yes | API health dependency probe | resolved by `api-core/storage` from the scenario id | API reports unhealthy if unreachable; no domain-owned product tables are registered. |
| Vrooli lifecycle | local platform | yes | API, UI, CLI | `.vrooli/service.json`, Makefile targets | Scenario should be started through lifecycle commands. |

## Vrooli Resources

`.vrooli/service.json` declares no shared Vrooli resources. Proto Health
reads the repository's descriptor and proto sources directly; SQLite is
scenario-owned and currently supports the API health check.

| Resource | Status | Reason | Revisit Trigger |
|---|---|---|---|
| None. | not-applicable | Repository files and scenario-owned SQLite cover the current API; no shared resource is declared. | Revisit if validation moves its inputs or persisted state to a shared service. |

## Scenario Dependencies

| Scenario | Status | Reason | Contract |
|---|---|---|---|
| code-facts | required (`must_start`) | Supplies source-level proof for proto adoption and endpoint implementation. | `CheckProtoAdoption` and `CheckEndpointProof` provide evidence; unsupported/error proof produces warnings while static checks continue. |
| git-control-tower | optional (`try_start`) | Supplies named baseline metadata when impact analysis resolves its default scope. | `ListBaselines` resolves the default impact baseline. If unavailable, impact analysis falls back to local Git `merge-base` and records the reason; callers can also provide an explicit Git ref. |

## Third-Party Services

| Service | Status | Reason | Contract |
|---|---|---|---|
| None. | not-applicable | Current integrations use local repository files and declared Vrooli scenarios; no third-party service is called. | Revisit if a validation path starts calling an external API or hosted service. |

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| SQLite | `PingContext` error | `/health` returns unhealthy dependency status. | health handler tests |
| code-facts | lifecycle discovery or RPC error | `ValidateScenario` returns a warning and keeps descriptor/static checks authoritative. | validation service tests with fake CodeFactsClient |
| code-facts analyzer | unsupported or unknown proof status | `ValidateScenario` emits unsupported-proof warnings instead of inferring source behavior. | validation service tests with fake proof reports |
| git-control-tower | scenario unavailable or no usable baseline | Impact analysis uses local Git `merge-base` and records the fallback reason; it returns an error only if that fallback also cannot resolve. Explicit Git refs bypass the baseline lookup. | `api/internal/impact` tests |

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`DATA.md`](DATA.md) — storage ownership
- [`../reference/configuration.md`](../reference/configuration.md) — environment and service manifest
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — deployment readiness
