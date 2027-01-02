# API endpoints

The generated [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) is the endpoint inventory and CLI mapping. Regenerate it from API modules and `cli/manifest.json` with `make endpoints` from the scenario root. Wire messages are defined in `packages/proto/schemas/react-component-library/v1/` and generated for Connect clients and handlers.

## System

`GET /health` is the unauthenticated REST readiness endpoint. The generated endpoint manifest records the remaining paths, methods, status codes, request and response shapes, and CLI mappings.

## Components

Component authoring and indexing operate on Git-tracked library files. Proto service definitions and the endpoint manifest are the contract sources; this page does not duplicate each operation's wire shape.

## Adding a new endpoint

Add or extend the domain `.proto`, implement its generated Connect handler, and register endpoint metadata in the handler module. Add a CLI mapping to `api/cmd/gen-endpoints/cli_commands_seed.json` when needed, then run `make endpoints`. Do not hand-edit `.vrooli/endpoints.json`. Add focused tests for the touched layers; see [testing guidance](../internal/TESTING.md) and [CLI commands](cli-commands.md).

## Cross-references

- [CLI commands](cli-commands.md) — runtime help and command ownership
- [Configuration](configuration.md) — environment settings
- [Architecture](../concepts/ARCHITECTURE.md#proto-as-the-canonical-contract) — proto contracts
- [Testing](../internal/TESTING.md) — endpoint checks
