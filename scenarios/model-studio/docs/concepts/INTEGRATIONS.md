# Integrations

## Required Local Tools

- **Model Forge (`resource-model-forge`)**: required installed host CLI for
  reads and mutations. Install it with `vrooli resource install model-forge`.
  It is a `native-host-tool`, not a supervised daemon, so it is intentionally
  absent from `dependencies.resources`. Set `MODEL_FORGE_BIN` only when the
  executable is not discoverable on `PATH`. If it is missing, Model Studio's
  API remains reachable and reports degraded health; forge-backed reads and
  actions are unavailable until the CLI is installed or configured.

## Delegated Integrations

- **AI Gateway**: routing owner; the studio never adds or reorders candidates.
- **Ollama / llama.cpp / vLLM**: adapter recipe targets; the studio writes a
  command but does not run or restart them.
- **image-tools**: image adapter owner; text adapter materialization is separate.
- **Capacity**: training admission owner; the studio only displays jobs.

## Boundary

Integration is by CLI argv and JSON. There is no shared in-process state. See
the [deployment guide](../operations/DEPLOYMENT.md) and [quickstart](../QUICKSTART.md)
for installation and setup steps.
