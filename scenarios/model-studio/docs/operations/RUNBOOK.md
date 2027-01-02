# Runbook

## Forge unavailable

Install the resource or set `MODEL_FORGE_BIN`. Restart the scenario. `/health`
should move from `degraded` to `healthy`.

## Promotion refused

Read the action response. The usual causes are a job that is not qualified, a
gate that no longer passes, or an experiment arm that is not attached. Fix the
owner state with `resource-model-forge`, then retry.

## Adapter materialization refused

The matrix is explicit: safetensors on llama.cpp requires convert/merge; AI
Gateway never loads weights; image-tools uses `variants adapter-manifest`.

## Dashboard is stale

Click Refresh. The API polls no external state; it reads the resource on each
request.
