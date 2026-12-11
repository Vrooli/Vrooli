# Troubleshooting

## Health is degraded

The forge binary is missing or not executable. Install `model-forge` or set
`MODEL_FORGE_BIN`. The API stays reachable so the dashboard can explain it.

## Action returns 502

The response includes `command`, `stdout`, `stderr`, and `error`. Run the same
command in a shell to see the full owner error. Common causes: a gate no longer
passes, an adapter is not registered, or a dataset file drifted.

## Adapter check exits non-zero

`merge_required`, `unsupported`, and `via_provider` are intentional refusals.
Use `adapters materialize` only for `hot_load` or `derived_model` targets.

## Report is empty

The data root has no jobs yet, or the API is reading a different root. The root
is shown under the title and in `/health`.
