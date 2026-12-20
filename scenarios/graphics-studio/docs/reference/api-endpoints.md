# API contract discovery

The wire contract lives in `packages/proto/schemas/graphics-studio/v1/`; the
registered endpoint metadata is generated into `.vrooli/endpoints.json` from
handler modules. Do not maintain an endpoint inventory in prose.

Use the generated Connect clients and service definitions to inspect method
shapes. Health is the REST lifecycle endpoint at `/health`. The CLI command
surface is declared separately in `cli/manifest.json`.

To change an endpoint, update its proto and handler metadata, then run the
scenario's `make endpoints` target to regenerate the endpoint manifest.
