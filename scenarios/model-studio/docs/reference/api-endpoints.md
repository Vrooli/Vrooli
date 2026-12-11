# API endpoints

| Method | Path | Result |
|---|---|---|
| GET | `/health` | Vrooli health envelope with `forge` dependency |
| GET | `/api/health` | `{status, service, forge_available, forge_bin, root}` |
| GET | `/api/report` | `model-variant-studio-report/v1` JSON, including lineage, workers, and image adapter handoffs |
| GET | `/api/actions` | Closed action catalog |
| GET | `/api/jobs/{id}/events` | Server-sent events proxying `jobs watch --follow --json` |
| GET | `/api/experiments/{id}/drilldown` | Per-case comparison from `studio drilldown` |
| POST | `/api/actions/{action}` | `{ok, action, command, output, stderr, error}` |
| GET | `/` | Embedded dashboard |

Action names: `experiments/create`, `experiments/compare`,
`experiments/promote`, `variants/promote`, `variants/rollback`,
`adapters/check`, `adapters/register`, `adapters/materialize`,
`engines/qualify`, `datasets/verify`, `serving/verify`, `plans/pin-tools`,
`workers/register`, `workers/dispatch`, `workers/release`.
