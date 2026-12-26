# What a tool can do

A program can discover a tool, inspect its inputs and run it with the same
settings a person uses. Start with the [tool reference](../reference/tools.md)
or ask the service for its current list.

```sh
image-tools tools list --json
image-tools tools list --family restore --json
```

## Read the contract

| Question | Field | Meaning |
| --- | --- | --- |
| What will it do? | `family` | Generate, edit, enhance, restore, extract or compose |
| How does it work? | `mechanism` | Compute directly, run inference or fetch a result |
| What runs it? | `engine` | Pixel transform, model job, structured analysis or clip handler |
| What does it take? | `io`, `settings` | Named ports and typed values with defaults, limits and choices |
| What needs to be available? | `requires`, `backends` | Processes, weights, network access and candidate providers |
| What changes about the picture? | `act`, `made`, `likeness` | The kind of change, how the result was made and whose appearance can be used |

The `compute` engine edits pixels and other supported formats in process.
A resize can run on one image or on successive frames. Its family describes
what a person wants to do. Its runner determines whether a frame is a valid
input. Every registered transform supplies its own implementation.

The `ai` engine owns jobs such as generating a picture or filling a masked
region. It also runs direct calculations used by an image workflow. Building
a normal map from a depth map is one such calculation. The `analysis` engine
returns structured results such as detected text or image dimensions.
The `video` engine accepts clips, image sequences and supported generation
requests. It can reuse a raster model through the tool's `model_operation`.

## Readiness and permission

The tool list states what is supported. The model registry records the
available implementations. Installed files, current resources, the chosen
route and the caller's intended use determine whether a particular request
can run. Inspect the model choice with `image-tools models select --help`
or use the model details in the app. The job system applies decisions
before admission and before release.

A new implementation of an existing model operation usually needs a model
record, with its provenance, runtime and supported operations. A new
operation needs a tool record and a runner. An ordered sequence of operations
can be saved as a tool using the same steps as a picture.

## Discovery and execution

`GET /api/v1/tools` serves cards for rendering controls. The shared
`CatalogService.GetOperationCatalog` RPC supplies typed ports and a JSON
schema for each operation. A program passes managed references and flat
settings to `ToolService.RunTool`. The same handler that accepts uploads
executes the request with the original caller identity. A single job returns
a job ID. A preset with finishing steps returns a saved run ID and revision.
Use `ToolService.GetToolRun` for that run's status and final result.

See [the API](../reference/api-endpoints.md), [CLI commands](../reference/cli-commands.md)
and [how to add and check a tool](../internal/CAPABILITY-MANIFEST.md).
