# Template proto sources

This folder is **not** a regular template directory.

At scenario generation time, `template-manager generate` reads the
`relocations` block in `template.json` and copies this entire `proto/`
tree into `packages/proto/schemas/<your-scenario>/`, substituting
`template-validation-python-uv-react-vite-deep-1796104971977243120` and `template_validation_python_uv_react_vite_deep_1796104971977243120` in both path components
and file content. The `proto/` folder does **not** appear inside the
generated scenario.

After relocation, the generator runs `make generate SCENARIO=<scenario-id>`
in `packages/proto/` so only this scenario's generated Go, TypeScript, and
Python artifacts are refreshed. The scenario id comes from the generation
request through Template Manager's `template-validation-python-uv-react-vite-deep-1796104971977243120` hook token.

## What's here

- `v1/shared/health.proto` — wire contract for the `/health` endpoint.
  Mirrors `packages/api-core/health/health.go`'s `Response` and
  `DependencyStatus` types field-for-field with matching JSON names so
  the api-core handler chain produces JSON that decodes into the
  generated proto type without translation.

  After relocation this lands at
  `packages/proto/schemas/<your-scenario>/v1/shared/health.proto`. The
  namespace comes from the relocation `to` path in `template.json`,
  not from a directory inside `proto/` — matching the convention used
  by every existing scenario in `packages/proto/schemas/`.

The `notes` example-domain proto files carry `@template react-vite/example`.
That annotation is intentional. It lets proto-health distinguish scaffold
reference contracts from scenario-owned contracts without guessing based on
generic domain names. Generated scenarios should remove the annotation only
when the contract is intentionally adopted as real scenario surface or
replaced by the scenario's own domain proto. The shared `health` and `errors`
contracts are conventional infrastructure contracts, not example-domain
scaffold, so they do not carry `@template`.

## Adding a new schema

After the scenario is generated, add new `.proto` files under
`packages/proto/schemas/<your-scenario>/v1/` (or a `v1/<domain>/`
subdirectory if the domain warrants its own folder). Then run
`cd packages/proto && make generate && make lint` and commit the
regenerated artifacts in `packages/proto/gen/`.

## Why this layout

`packages/proto/schemas/` is the canonical source of truth for every
scenario's wire contracts. Keeping the template's protos here as a
relocation source — rather than directly in `packages/proto/schemas/` —
prevents the template's protos from leaking into builds: a scenario's
generated artifacts always come from its own substituted copy at
`packages/proto/schemas/<your-scenario>/`, never from this template tree.

See `templates/scenarios/react-vite/template.json::relocations` for the
generator wiring and `internal/cli/scenariohandlers/template_runtime.go`
for the relocation implementation.
