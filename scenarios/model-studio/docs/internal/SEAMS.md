# Seams

| Seam | Purpose | Test |
|---|---|---|
| `Forge.Run` | subprocess boundary to the resource | fake shell fixture |
| `Forge.Available` | binary resolution without starting work | health degraded test |
| `NewServer(forge, static)` | HTTP surface with injected forge | httptest |
| `actionArgs` | closed request-to-argv mapping | table tests |
| `requestTo` | CLI HTTP client with injectable writer | CLI tests |

The seams keep the scenario testable without a GPU, model runtime, or live
resource.
