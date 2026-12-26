# Configuration

| Variable | Default | Meaning |
|---|---|---|
| `API_PORT` | `17555` | API and dashboard port assigned by the lifecycle |
| `MODEL_FORGE_BIN` | `resource-model-forge` | Exact forge binary |
| `MODEL_FORGE_DATA_ROOT` | resource default | Transformation data root |
| `RESOURCE_DATA_DIR` | unset | Fallback data root |
| `MODEL_STUDIO_API_URL` | derived | CLI API base; overrides port discovery |

No secrets are read by this scenario. It is a local read/control surface over
the resource's supported CLI.
