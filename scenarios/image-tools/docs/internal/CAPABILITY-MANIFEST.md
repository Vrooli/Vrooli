# Capability manifests

`api/internal/capability/manifests.seed.json` is the single declaration set for
image-tools operations. `api/internal/capability/capability.go` loads and
validates it. Do not add a second operation registry or hand-maintained UI/CLI
catalog.

## What a manifest owns

An operation manifest declares its stable ID, user-facing family, runtime
engine, execution mechanism, input/output ports, environment requirements,
ordered backend preference, consent weight, and supported presentation or
parameter metadata. `engine` identifies the runner (`ai`, `analysis`, `compute`,
`video`, or `unwired`); `family` groups operations by user intent. Neither field
is a Go package name.

The model registry owns weight identity, hardware fit, provenance, rights, and
enabled state. Technique and adapter owners define executable pipelines and
compatibility. The manifest does not own inference code or model facts. See
[`TECHNIQUE-SUBSTRATE.md`](TECHNIQUE-SUBSTRATE.md) for the owner map and
[`../concepts/CAPABILITY-MODEL.md`](../concepts/CAPABILITY-MODEL.md) for the
classification rules.

## Generated projections

Run `make capability-gen` from `scenarios/image-tools` to regenerate:

- `ui/src/features/workspace/capabilityCatalog.generated.ts`
- `cli/domains/ai/commands.generated.go`
- `cli/domains/ops/commands.generated.go`
- `ui/src/features/workspace/opSpecs.generated.ts`
- `api/internal/opparams/params.generated.go`
- `ui/src/features/workspace/opParams.generated.ts`
- `api/internal/wireops/bindings.generated.go`

Generated files are derived output. Edit the manifest, the proto parameter
contract, or the generator's owner as appropriate; do not hand-edit generated
files. `make capability-gen` is a generator, not a check-only command.

The separate `cli/manifest.json` does not yet describe the generated AI and
deterministic handler families. That discovery/governance gap is tracked in
[`PROBLEMS.md`](PROBLEMS.md); generated CLI commands remain reachable and their
tables are still produced from this manifest/proto data.

## Validation boundary

The loader rejects malformed declarations. Capability and generator checks
verify engine membership, backend/model references, parameter schema agreement,
and generated output freshness. Use the scenario's current Makefile targets and
`docs/internal/TESTING.md` for owner-specific validation. A successful generation
does not prove every model is installed or every runtime path is ready.

## Historical context

The previous design document described the implementation sequence and its
pre-manifest measurements. The code and generated surfaces have since changed;
those old counts are not current measurements. The completed D1–D13 substrate
work is summarized in [`MATURATION-PLAN.md`](MATURATION-PLAN.md), and dated
delivery evidence remains in [`PROGRESS.md`](PROGRESS.md).
