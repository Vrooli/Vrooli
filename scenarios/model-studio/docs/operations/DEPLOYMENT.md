# Deployment

1. Install the resource CLI: `vrooli resource install model-forge`.
2. Start the scenario: `vrooli scenario start model-studio`.
3. Wait once for startup: `vrooli scenario wait model-studio`.
4. Verify: `vrooli scenario status model-studio` and `model-studio health`.
5. Stop: `vrooli scenario stop model-studio`.

The control plane supplies `API_PORT`. The API binds loopback. The forge binary
is resolved from `MODEL_FORGE_BIN` or `PATH`. The data root is the resource's
default unless `MODEL_FORGE_DATA_ROOT` is set in the scenario environment.
