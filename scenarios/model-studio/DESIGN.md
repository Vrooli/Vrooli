# Model Studio design

Model Studio is a local operator console over the transformation plane. It is
deliberately not a training runtime, model registry, or router.

## Shape

- `api/` is a Go standard-library HTTP server.
- `api/static/index.html` is the embedded dashboard.
- `cli/` is a thin client over the same API.
- Every read goes through `resource-model-forge studio report --json`.
- Every mutation goes through one closed `resource-model-forge` command.

## Why subprocess

The resource owns the ledger, datasets, jobs, gates, and variant catalog. Importing
those internals into a scenario would couple the deploy surfaces and duplicate
validation. The CLI is the supported contract, and the studio can show the exact
argv it ran.

## Safety

- Bind loopback only.
- Closed action vocabulary.
- No shell composition; args are an argv slice.
- No model weights, no serving-policy edits, no routing decisions.
- A browser action still re-checks the forge gate; the operator owns the decision.

## Non-goals

Not a public multi-tenant service, not a GPU scheduler, not a second AI Gateway.
