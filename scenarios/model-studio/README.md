# Model Studio

Model Studio is the interactive operator surface for the model transformation
plane. It shows jobs, experiments, adapters, promoted variants, serving plans,
and pending repairs together, and offers the mutations that are safe to
delegate to `resource-model-forge`.

It is deliberately thin:

- the API reads the report through `resource-model-forge studio report --json`;
- every action shells the supported `resource-model-forge` CLI;
- it never trains inline, edits a serving policy, routes traffic, or owns model
  weights.

## Run

```bash
make start
# or
vrooli scenario start model-studio
```

The API binds to `127.0.0.1:${API_PORT:-17555}` and serves the dashboard at `/`.

```bash
model-studio report
model-studio health
model-studio actions
model-studio watch job-lora
model-studio drilldown exp-workflow-1
model-studio action experiments/compare --data '{"id":"exp-workflow-1"}'
model-studio action adapters/materialize \
  --data '{"id":"job-lora","target":"ollama","base_model":"qwen3:1.7b"}'
```

The dashboard shows a derived lineage graph, follows a job's durable progress
stream, opens a per-case side-by-side experiment drill-down, displays paired
case statistics, shows workers, their slot counts, runtime-bundle digests, the managed runtime
catalog, and their job assignments, projects image adapter handoffs with the exact
image-tools import command and owner receipt state, and shows measured resource
evidence (wall time, peak VRAM, throughput,
rows/tokens, and abliteration strength) from the durable receipts. It never
imports an image adapter itself.

## Environment

| Variable | Meaning |
|---|---|
| `API_PORT` | API and dashboard port; default `17555` |
| `MODEL_FORGE_BIN` | Exact `resource-model-forge` binary; default resolves on `PATH` |
| `MODEL_FORGE_DATA_ROOT` | Transformation data root; falls back to `RESOURCE_DATA_DIR` |
| `MODEL_STUDIO_API_URL` | CLI base URL override (otherwise `API_PORT`, then `vrooli scenario port`, then 17555) |

If the forge binary is missing, `/health` reports `degraded` and the dashboard
shows `forge unavailable`. The read and control actions then fail with the exact
command and stderr, not a silent empty page.

## Actions

The dashboard and CLI expose the commands that change durable transformation
state:

| Action | Underlying command |
|---|---|
| `experiments/create` | `experiments create --job ...` |
| `experiments/compare` | `experiments compare --id ...` |
| `experiments/promote` | `experiments promote --id ...` |
| `variants/promote` | `variants promote --job ...` |
| `variants/rollback` | `variants rollback --role ... --reason ...` |
| `adapters/check` | `adapters check --id ... --target ...` |
| `adapters/register` | `adapters register --job ...` |
| `adapters/materialize` | `adapters materialize --id ... --target ... --base-model ...` |
| `engines/qualify` | `engines qualify --recipe ...` |
| `datasets/verify` | `datasets verify --file ...` |
| `serving/verify` | `variants serve-verify --plan ...` |
| `plans/pin-tools` | `plans pin-tools --file ... --out ...` |
| `workers/register` | `workers register --id ...` |
| `workers/dispatch` | `workers dispatch --job ... --worker ...` |
| `workers/release` | `workers release --job ...` |

Read-only streams and drill-downs are separate from the mutation vocabulary:

| Surface | Result |
|---|---|
| `GET /api/jobs/{id}/events` | Server-sent events proxying `jobs watch --follow --json` |
| `GET /api/experiments/{id}/drilldown` | Per-case arm comparison from `studio drilldown` |

Training execution (`jobs run`), serving apply/rollback, and image-tools import
remain explicit owner commands. The studio can show the plan and the receipt,
but it does not start a GPU job or restart a runtime from a web request.

## Boundaries

- Read projection: `packages/modelvariant/studio` through the resource CLI.
- Mutations: the resource CLI only.
- Routing: AI Gateway, never this scenario.
- Training: `resources/model-forge` and its pinned engines.
- Artifact ownership: the serving resource or image-tools, never this scenario.

## Security

The API binds to loopback and has no authentication because it is a local
operator surface. Do not expose it on a public interface. It accepts only the
closed action vocabulary above and passes arguments as an argv, never through a
shell.
