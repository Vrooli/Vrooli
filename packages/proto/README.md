# Vrooli Proto Contracts

This package hosts Protocol Buffers schemas for inter-scenario contracts and their generated artifacts (Go, TypeScript, Python). Source files live under `schemas/`; generated code lives under `gen/` and is committed.

> **Style Guide**: For detailed naming conventions, file headers, layer architecture, and documentation requirements, see [STYLE_GUIDE.md](./STYLE_GUIDE.md).

## Quickstart

- Edit `.proto` files in `schemas/`.
- Regenerate one schema change: `cd packages/proto && make generate SCENARIO=<scenario>`
- Deliberate full-fleet rebuild: `cd packages/proto && make generate`
- Lint: `cd packages/proto && make lint`
- Breaking check: `cd packages/proto && make breaking SCENARIO=<scenario>`
- Keep `gen/` in sync with `schemas/` before committing.
- Preview deterministic orphan cleanup: `cd packages/proto && make cleanup`
- Apply deterministic cleanup explicitly: `cd packages/proto && go run -mod=mod ./cmd/protogen cleanup --apply`
- Do not use `buf generate` directly for routine edits: it bypasses import-closure
  scope, output-digest repair, manifests, and the atomic artifact boundary. The
  Darwin Bridge bootstrap's documented Go-only fallback is the sole intentional
  exception.
- JSON serialization: Vrooli HTTP JSON endpoints use proto field names (`snake_case`) on the wire. Go writers use `protojson.MarshalOptions{UseProtoNames: true}`; TypeScript writers use `toJsonString(..., { useProtoFieldName: true })`. TypeScript `fromJson` accepts both proto field names and JSON/lowerCamel names, so UI readers should parse through generated descriptors instead of manually reshaping payloads.

## Type-safety guidance

- Prefer typed fields over raw `Struct` payloads wherever available. For BAS, use `metadata_typed` / `settings_typed` instead of the deprecated maps, and only rely on map/Struct fields for provider-specific extensions that are truly dynamic.
- `JsonValue`/`JsonObject`/`JsonList` now live in `common.v1` so all scenarios can share the same typed JSON primitives; migrate imports accordingly.
- Optional scalars (`optional string ...`, `optional int64 ...`) are present throughout the BAS timeline/billing contracts to distinguish “unset” from zero values. In generated code, check presence (e.g., `HasError` in Go or truthy `error` plus `hasError()` in TS) instead of assuming defaults.
- `JsonValue` supports explicit nulls and raw bytes; use these when round-tripping JSON that contains `null` or binary blobs instead of dropping intent or coercing to zero values.
- `@vrooli/proto-types` ships generated TypeScript sources. TypeScript consumers should use `moduleResolution: "bundler"` (as Vite does) so extensionless generated imports resolve; direct Node ESM/NodeNext loading is not supported by the current `protoc-gen-es` output. CJS consumers should bundle/transpile to ESM.

## Design package interchange

The experimental `common.v1.DesignInterchangePacket` contract lets design
owners retain their native payload while sharing a bounded semantic projection,
hash-bound assets/evidence, rights assertions, lineage, and explicit adapter
dispositions. See [design-interchange-v1.md](docs/design-interchange-v1.md)
for invariants and current owner adoption status. The shared envelope alone
does not establish cross-owner conversion.

## JSON casing & compatibility

- Vrooli APIs/WebSockets expect proto-name JSON (`snake_case`) for structured proto messages. Use generated descriptors and explicit writer options:
  - Go: `protojson.MarshalOptions{UseProtoNames: true}`, `protojson.UnmarshalOptions{DiscardUnknown: false}` for ingress that must reject unknown fields.
  - TypeScript read: `fromJson(MessageSchema, payload, { ignoreUnknownFields: true })`
  - TypeScript write: `toJsonString(MessageSchema, message, { useProtoFieldName: true })`
  - Python: `json_format.ParseDict(..., preserve_proto_field_name=True)`
- Multipart/form-data and raw file uploads are transport exceptions: keep file bytes in multipart parts or binary streams, and encode any structured metadata part with proto JSON.
- `Execution.execution_id` keeps `json_name = "id"` for compatibility with existing BAS responses.

## Usage examples

### TypeScript
```ts
import { fromJson, toJsonString } from '@bufbuild/protobuf';
import { ExecutionTimelineSchema } from '@vrooli/proto-types/browser-automation-studio/v1/timeline_pb';

const timeline = fromJson(ExecutionTimelineSchema, apiPayload, {
  ignoreUnknownFields: true,
});

const serialized = toJsonString(ExecutionTimelineSchema, timeline, {
  useProtoFieldName: true,
});
```

### TypeScript (landing-page)
```ts
import { fromJson } from '@bufbuild/protobuf';
import { GetPricingResponseSchema } from '@vrooli/proto-types/landing-page-react-vite/v1/pricing_pb';

const pricing = fromJson(GetPricingResponseSchema, payload, {
  ignoreUnknownFields: true,
});

const monthlyPlanMetadata = pricing.pricing?.monthly[0]?.metadataTyped;
```

### Go
```go
jsonOpts := protojson.MarshalOptions{UseProtoNames: true}
payload, _ := jsonOpts.Marshal(timeline)

var parsed basv1.ExecutionTimeline
if err := protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(payload, &parsed); err != nil {
	// handle error
}
```

### Python
```py
from google.protobuf import json_format
from browser_automation_studio.v1 import timeline_pb2

parsed = json_format.ParseDict(
    data,
    timeline_pb2.ExecutionTimeline(),
    ignore_unknown_fields=True,
    preserve_proto_field_name=True,
)
```

## Adoption

- Go: scenarios that import `github.com/vrooli/vrooli/packages/proto/gen/go/...` must add a local `replace github.com/vrooli/vrooli/packages/proto => ../../../packages/proto` (path adjusted per module) so proto adoption stays explicit and workspace-independent. Go package names mirror scenario slugs with underscores, e.g. `browser_automation_studio_v1` and `landing_page_react_vite_v1`.
- TypeScript: `@vrooli/proto-types` is published from `gen/typescript` as generated `.ts` sources. Its generated package manifest exports each generated subpath, includes the `.ts` files in tarballs, and declares `@bufbuild/protobuf` as a runtime dependency. Consumers adopt it through governed local `file:` dependencies rather than a shared workspace; transpilation belongs to the consuming UI build.
- Python: generated under `packages/proto/gen/python`; Tier 1 import support is not guaranteed yet (Protovalidate annotations require additional Python packaging), but you can install this directory in editable mode for local experiments.

## Package Governance

`proto` is a governed schema/contract package that owns its generated outputs, including `@vrooli/proto-types`.

- Scenario-adoptable: yes
- Allowed consumer classes: `scenario_ui`, `template_ui`, `scenario_test`, `scenario_api`, `scenario_cli`, `template_api`, `template_cli`
- Supported adoption modes: `file_dependency`, `go_module_replace`, `generated_artifact`
- Refresh strategy: generate first, then apply consumer-specific refresh behavior

Canonical operator flow:

```bash
vrooli package info proto
vrooli package generate proto
vrooli package dependents proto
vrooli package refresh proto all --no-restart
```

`make generate` remains useful for deliberate full-fleet rebuilds when working
directly inside `packages/proto`, but a routine schema edit should use
`vrooli package generate --scenario <scenario>` or the equivalent
`make generate SCENARIO=<scenario>`. Generation is staged and advisory-locked;
unchanged outputs are not rewritten. Scoped runs include reverse dependents and
the requested owner's complete import closure automatically, so callers do not
need to enumerate imported schema owners by hand. The `--changed` path also
compares each lockfile's recorded output digests, so edited or missing generated
files are repaired even when the source closure is unchanged. See
[docs/package-governance.md](../../docs/package-governance.md#1)
for the canonical policy.

`protogen cleanup` is the fleet-wide reconciliation command. It defaults to a
dry run and discovers generated owner footprints and manifests with no active
`.proto` source, plus empty retired owner directories. `--apply` performs a
full staged generation so the descriptor, generated languages, and manifests
converge together. It does not delete individual messages based only on local
reachability; review those advisory candidates through `proto-health` first.

Runtime artifact snapshots are separate from the committed `gen/` projection.
On a new computer, `go run ./cmd/protogen generate --changed` creates the
first snapshot even when the checkout is current. It checks the staged
owner locks, output digests and descriptor coverage before publishing.
`gen/descriptor/image.lock` records the Buf workspace input digest and image
digest. Rebuild both with `make descriptor` after schema changes. A retired
owner with a leftover lock requires fleet reconciliation via `protogen cleanup`.
Bootstrap uses the committed Go vendor tree without compiler plugins. After a
source update brings current generated files, a whole-tree `--changed` run
also checks the active snapshot against the new schemas. If it is stale the
same validation publishes the new files before a consumer can materialize
the old output. A current selection, a scoped no-op and last-known-good
fallbacks stay in place. Corrupt records with no valid fallback require an
explicit refresh.

For a clean checkout, keep the vendored Go modules, including the local
replacements under `vendor/github.com/vrooli/`, alongside both Buf source
trees. Refresh those modules with the [dependency gateway](../../docs/package-governance.md)
using `scenario-dependency-analyzer deps vendor --module packages/proto --preserve googleapis,protovalidate --apply`
from the repository root. Bridge checks the shipment against `vendor/modules.txt`
before sending the source tree to the new computer.

The default store is `$HOME/.vrooli/artifacts/proto`; set
`VROOLI_PROTO_ARTIFACT_ROOT` only for an isolated candidate or sandbox, never
for a shared checkout-local store; generation rejects artifact roots inside
the repository. `artifact status` validates active and
last-known-good selections without creating reader leases. `artifact cleanup`
collects only expired, unselected snapshots and preserves active, last-known-
good, and live-leased snapshots. `make clean-staging` removes only abandoned
protogen staging trees; unlike `make clean`, it leaves `gen/` intact.

## Language support matrix

This repo generates Protobuf code for multiple languages, but “generated” does not necessarily mean “supported”.

Definitions:
- Tier 0 (Generate): Code is generated in `packages/proto/gen/<lang>/`.
- Tier 1 (Import): Downstream projects can import the generated code without extra, undocumented dependencies.
- Tier 2 (Validate): We run Protovalidate in this language at defined boundaries (ingress/compile/runtime).

| Language | Tier 0 | Tier 1 | Tier 2 | Notes |
|---|:---:|:---:|:---:|---|
| Go | Yes | Yes | Partial/Planned | Protovalidate annotations may require adding protovalidate Go deps in consumers. |
| TypeScript | Yes | Yes | Partial/Planned | Runtime validation uses `@bufbuild/protovalidate` in validating services only. |
| Python | Yes | No (today) | No | If any schema imports `buf/validate/validate.proto`, generated Python imports `buf.validate.validate_pb2`, which is not currently shipped in `gen/python`. Python Tier 1 requires either vendoring/generating Protovalidate protos into `gen/python` or depending on a Protovalidate Python SDK that provides them. |

## BAS schema notes

The BAS proto files follow a layered import hierarchy (documented in each file's header via `@layer`, `@domain`, `@imports` annotations):

- **Layer 0 (Base):** `base/shared.proto` (enums, RetryStatus, EventContext), `base/geometry.proto` (BoundingBox, Point, NodePosition)
- **Layer 1 (Domain):** `domain/selectors.proto` (SelectorCandidate, ElementMeta), `domain/telemetry.proto` (ActionTelemetry, TimelineScreenshot)
- **Layer 2 (Actions/Workflows):** `actions/action.proto` (ActionDefinition), `workflows/definition.proto` (WorkflowDefinitionV2)
- **Layer 3 (Timeline/Recording):** `timeline/entry.proto` (TimelineEntry - unified format), `recording/session.proto`
- **Layer 4 (Execution/Timeline Container):** `execution/execution.proto`, `timeline/container.proto` (ExecutionTimeline)
- **Layer 5 (API/Projects):** `api/service.proto` (WorkflowService gRPC), `projects/project.proto`

Key types:
- `ActionDefinition` (actions/action.proto): Unified action type for recording, workflows, and execution
- `TimelineEntry` (timeline/entry.proto): **Unified format** for both streaming and batch timeline data
- `EventContext` (base/shared.proto): Unified origin/outcome context for recording and execution
- `ExecutionTimeline` (timeline/container.proto): Container for batch timeline retrieval
- `WorkflowDefinitionV2` (workflows/definition.proto): Canonical workflow storage format
- `recording/session.proto`: Session management (create, start, stop, get actions)

## Landing-page schema notes

- Pricing/billing metadata maps now include `metadata_typed` so clients can avoid `google.protobuf.Value` and stay type-safe across pricing, sessions, subscription status, and wallet transactions.
- Use `common.v1.JsonValue` for flexible-yet-typed metadata instead of raw `Struct`/`Value`.

## Adding a new scenario

When creating proto definitions for a new scenario:

### 1. Create the directory structure

```bash
mkdir -p schemas/<scenario-name>/v1
```

### 2. Create your proto files

Follow the layer hierarchy (see [STYLE_GUIDE.md](./STYLE_GUIDE.md) for details):

| Layer | Purpose | Examples |
|-------|---------|----------|
| 0 | Base types, enums | `base/shared.proto` |
| 1 | Domain models | `domain/models.proto` |
| 2 | Actions, workflows | `actions/action.proto` |
| 3 | Aggregates, sessions | `recording/session.proto` |
| 4 | Runtime state | `execution/execution.proto` |
| 5 | API services, projects | `api/service.proto` |

Use `@stability` to describe the contract the scenario serves. Reserve
`stable` for implemented services. Proto Health derives the layer, domain
and imports from the schema and flags `@layer`, `@domain` and `@imports` as
[deprecated annotations](../../scenarios/proto-health/api/internal/validation/service.go).

### 3. Generate and verify

Follow the canonical [proto pipeline](../../docs/development/proto.md#adding-a-new-proto)
for scoped generation, reverse-dependency handling, lint, breaking checks, and
committed-artifact verification. It owns the staging and publication details.

### 5. Import in your scenario

- **Go**: Add the required local `replace` directive to point at `packages/proto`
- **TypeScript**: Import from `@vrooli/proto-types/<scenario-name>/v1/<file>_pb`
- **Python**: Import from `<scenario_name>.v1.<file>_pb2`

## Protovalidate

Protovalidate provides **declarative validation rules** directly in your proto definitions. This complements client-side validation (like Zod) by ensuring validation rules are defined once and enforced consistently across all languages.

### When to use Protovalidate

- **API ingress**: Validate incoming requests before processing
- **Critical business logic**: Enforce invariants at the proto level
- **Cross-language consistency**: Same rules in Go, TS, Python without duplication

### Current support

| Language | Status | Notes |
|----------|--------|-------|
| Go | Partial | Requires `protovalidate` Go module in consumers |
| TypeScript | Partial | Uses `@bufbuild/protovalidate` in validating services |
| Python | Not yet | Requires vendoring Protovalidate protos |

### Example annotation

```protobuf
import "buf/validate/validate.proto";

message CreatePlanRequest {
  string plan_name = 1 [(buf.validate.field).string.min_len = 1];
  int64 price_cents = 2 [(buf.validate.field).int64.gte = 0];
}
```

**Note**: For UI applications, Protovalidate is typically used server-side. Client-side validation (Zod) provides immediate feedback to users, while Protovalidate provides a backend safety net. See the `ui-health` skill in prompt-manager for client-side validation patterns.

## Troubleshooting

For syntax/import failures, compatibility findings, and stale generated output,
follow [Proto Codegen Pipeline troubleshooting](../../docs/development/proto.md#troubleshooting).
That page is the authority for the staged generation and verification workflow.

### TypeScript import issues

- Generated package subpaths use exports such as `@vrooli/proto-types/vrooli-onboarding/v1/permissions/permissions_pb`.
- Ensure the consumer `tsconfig.json` uses `"moduleResolution": "bundler"` (or a bundler-compatible setup). The current generated `.ts` files use extensionless relative imports, so NodeNext/Node16 module resolution reports missing `.js` extensions.
- The package contains generated TypeScript, not precompiled JavaScript. The consumer's build tool must transpile those sources.

### Python import errors

Python Tier 1 support is limited. If you see `ModuleNotFoundError` for `buf.validate`:
- Protovalidate annotations require additional Python packaging
- For local development, install `gen/python` in editable mode
- Consider vendoring Protovalidate protos if needed
