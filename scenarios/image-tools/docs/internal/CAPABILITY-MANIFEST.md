# The Image Tools list

[manifests.seed.json](../../api/internal/capability/manifests.seed.json) is the
editable record for each tool. The API embeds it. Studio, the CLI, Program
Runtime, and the [tool reference](../reference/tools.md) consume its projections.
A saved step keeps the tool identifier and the values used for that step.

## Follow a tool

From the scenario directory, inspect one record and its live contract.

```sh
node core/ask.mjs tool resize
image-tools tools list --family edit --json
image-tools ops resize picture.png --width 480 --out small.png
```

Each record has a stable `id`, a plain `name`, a short `line`, a `group`,
an icon, and a technical summary. Use `io.inputs` and `io.output` for named
ports. A compute tool with a single required image in and one image out can
omit `io`. A text port takes its value from settings. A mask or reference
uses the named media port.

Each setting declares its label, value type and default. Numeric controls
supply a range and step. A pick control names the values the handler actually
accepts. Pixel controls declare their wire type, such as `Int32` or `Double`.
A list carries an array in the request. Model controls marked `parameter`
use `op_params` and its `params_schema`. The shared prompt and seed travel in
typed AIParams fields so the job system distinguishes an explicit zero seed
from an omitted seed. The native CLI derives ranges, choices and prerequisites
from these declarations. An entry in `ai_arguments` can map a historical flag
to its setting with `control`. Video upload arguments come from the ports.
The first file is positional and the next file uses its port name as a flag.

Ideas pair a short name with validated settings. An idea may depend on the photograph
or its light level. Selection menus get their ordered prompts from
`suggestions` on the applicable tools.

The tool's `act`, `made`, `likeness`, and `consent_weight` supply facts to the
decision service. A second image may change what a tool makes and which
agreements it needs. Keep media ports and decision facts consistent. For
example, clip editing can place an overlay and segmentation can replace a
background. Both declare that second image and the joined result.

The `engine` selects the execution handler. A model-backed tool declares
ordered backends. A local technique names its provider and the Go builder
used to launch it. The compiler checks those builders. A provider owns its
programs and environment. Model weights and installed state remain in the
model registry. See [the capability model](../concepts/CAPABILITY-MODEL.md).

## Follow a saved run

A preset with `post_steps` creates a revision through the same steps engine
as the native upload command. The print dimensions are settings of the
finishing step. The model receives only its typed generation options.
`ToolService.RunTool` returns a saved run ID and revision. The caller can use
`ToolService.GetToolRun`, `image-tools tools get RUN_ID` or the Program
Runtime binding `image-tools/tools/get` to read progress and the final result.
Single jobs remain available through JobsService.

## Add a pixel tool

1. Add a record with `engine` set to `compute` and its settings. With no
   explicit command, the CLI uses `ops` and a hyphenated form of the identifier.
2. Add the transform to the [pixel runner](../../api/internal/ops/ops.go).
   Use the generated `opid` constant. Choose `frameOp` only for transforms
   that can run independently on successive frames.
3. Write a behavior test using made-up pixels. Check the returned pixels or
   bytes. If the operation has a saved-step form, check round-trip behavior.
4. Run `make capability-gen` and `make capability-check`. Include the generated
   files with the source change. For a changed host provider, regenerate its
   matrix with `make backends-doc`.

The projection writes typed Go settings, parsers for persisted inference
values, operation constants in both Go modules, provider bindings, the
TypeScript cards, CLI handlers' argument tables, the CLI manifest, and
the tool reference. Only general commands are edited in
[commands.json](../../cli/commands.json).

## Check the contract

```sh
node core/ask.mjs gaps api/internal/capability/manifests.seed.json
make capability-check
make capability-e2e
python3 core/check.py
```

The build checks both directions between the manifest and executable
operations, verifies generated files byte for byte, and flags bare operation
identifiers in production Go and TypeScript. Use generated `opid` constants
in Go and `toolById` in Studio. The checks recognise unrelated uses such as
a field called `filter` or a multipart part called `overlay`.

The end-to-end check creates a temporary copy of the Go sources. It proves
that an undeclared runner fails, adds a new setting and tool, and checks
that an unrelated hard-coded operation fails. It builds the CLI and uses
an isolated HTTP router with in-memory blobs to execute both the local
command and the typed agent call. Both must change the pixels. The proof
suite checks permission decisions and step behavior and exercises planted
faults against clean copies.

## Preserve callers

New scalar controls use the flat settings object. The upload endpoint also
accepts existing wrapped `OpParams` bodies, camel-case field names and encoded
64-bit integers. Layered scenes keep their structured wire contract. Existing
proto members are covered by regression cases. Adding a new pixel operation
does not require extending the old oneof.

A removed public tool belongs in `retired` with a reason. Historical registry
rows remain readable. Neither a retirement notice nor a private checker
registers a public command or a card. A typed call to a retired identifier
returns `not_found`.
