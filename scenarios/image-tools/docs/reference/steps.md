# Edit, reopen and replay a picture

Studio, Make, named Looks and preset recipes use the same revision store in
[`api/internal/steps`](../../api/internal/steps). The owner keeps the original
and every saved revision. A revision describes the work. The run records which
step has finished and the result the owner can see.

## Try an edit

Upload a file with `image-tools steps asset picture.png`. Put the returned
`ref` in `input_ref` in a file named `edit.json`. A library photo can instead
be opened with `photo_id`. This example changes the light, keeps an independent
branch from the original and finishes with a greyscale version of the first
step.

```json
{
  "title": "Afternoon",
  "input_ref": "inputs/steps/REPLACE_WITH_UPLOAD_DIGEST",
  "steps": [
    {"id": "light", "tool": "adjust", "params": {"brightness": 12}},
    {"id": "small", "tool": "resize", "from": "original", "params": {"width": 640}},
    {"id": "print", "tool": "filter", "from": "light", "params": {"filter": "grayscale"}}
  ]
}
```

```sh
image-tools steps create edit.json
image-tools steps render DOCUMENT --revision REVISION
image-tools steps get DOCUMENT --revision REVISION
```

Use the document and revision IDs from the first response. Rendering returns
after the run has been saved. Read the same revision to check its status and
`result_ref`. Use the checked send operation for export. A preview can differ
by rounding because the server resizes the image, area mask, crop and pixel
settings to fit the requested tile.

## HTTP contract

Paths below are relative to `/api/v1/steps`. See the [typed Studio client](../../ui/src/api/steps.ts)
for the complete wire shapes and [CLI commands](cli-commands.md) for command
syntax. The HTTP owner comes from verified request context. IDs and managed
references cannot change that owner.

| Request | What it does |
|---|---|
| `POST /assets` | Accepts one multipart `file` and returns a managed reference, MIME type and known pixel dimensions. |
| `POST` | Creates a picture, a draft or a saved tool. An empty strip gives an original revision. |
| `GET` | Lists heads, optionally filtered by `photo_id` and `kind`. The tool list includes read-only bundled entries. |
| `GET /{id}` | Returns the selected head or the supplied `?revision=`. Versions are ordered oldest first. |
| `PUT /{id}` | Creates a revision from the selected head. Supply `base_revision` to detect a competing edit with HTTP 409. |
| `POST /{id}/render` | Accepts `{"revision":"…","remake":false}`. Use `remake` only after choosing to replace out-of-date work. |
| `POST /{id}/restore` | Moves the selected head to `{"revision":"…"}`. Every other revision remains available. |
| `POST /preview` | Accepts `input_ref`, one instant `step` and optional `max_edge` up to 1024. Returns a checked PNG. |
| `POST /batch` | Applies `steps` to one `photo_id` and returns the prior revision as `before` plus the queued `picture`. See [desktop access](license.md). |
| `POST /keep` | Pins a managed result by `{"ref":"out/…"}`. |

Use a unique step ID within a strip. Leaving out `from` uses the previous
enabled output. `from` can name `original` or an earlier step. A step can
take a different `input_ref` and one `reference_ref` or `reference_step`.
An external reference may be a managed blob or `library:PHOTO_ID`. The server
resolves and checks it when saving the revision. The last enabled output is
the selected result. Use `off` to leave a step in the strip while skipping it.

A white pixel in an instant `mask_ref` applies the edit. Black or transparent
pixels keep the original. These operations require unchanged geometry and
produce lossless PNG. For a collage, use `composite` with canvas `width`,
`height` and `background` settings plus `plates` on the step. Each plate
contains `ref`, `x`, `y`, `width` and `height` in whole pixels. The compositor
centre-crops each source to fill its rectangle. The input limit is 32 photos,
128 MiB in total and 32 million placed pixels. The checks see every original.

The server computes state, chosen results and history. Send only authored
fields when creating a revision. A picture with no AI seed gets a
nonnegative 31-bit seed during planning. The service keeps that choice
through recovery and edits to independent branches. Direct AI requests
draw from the same range after the idempotency check. An explicit zero
remains zero. Model-backed cards use
local execution by default. Consent, configured models, host capacity and
before and after checks apply when a step runs.

Saving a draft does not probe the host. After acceptance, automatic model
selection runs when that step's actual inputs are ready. The selection and
downstream recipes are recorded in `step_binding` before queue admission.
A missing model leaves the draft and any earlier completed steps ready
for retry.

Book-art presets open as generation, upscale and print steps. The first card
keeps the original prompt and tool id. It also sets `generation_only` so
editing a saved strip or applying a copy cannot duplicate the other steps.
Page dimensions belong to the print step. Editing, moving or removing any of
these steps works like an edit to an individually added step.

## What happens when an edit changes

The recipe includes the tool declaration and rendering version, settings,
seed, selected model and its source record, the recipe of the preceding input
and the other sources, including adapter versions and conditioning image bytes.
Stored results are scoped by owner and recipe. An
identical recipe can reuse its prior pixels. A changed source invalidates
only its dependants.

| Step state | Meaning |
|---|---|
| `quick` | Replay an instant edit when its inputs are ready. |
| `waiting` | No matching slow result has been made. |
| `good` | A matching result is available. |
| `old` | The previous slow result is still visible. Choose to remake it or set `use_ref` to a previous result of this step. |
| `off` | Pass the previous output through. |

A run can be `draft`, `running`, `completed`, `failed` or `stale`. A stale
run cannot publish a partial picture. Retrying a failure keeps completed
steps and adds a new attempt to the failed step. A job admitted just before
a process interruption is found by the original operation UUID. The library
reads the latest completed selection through `step_current_result`. A new
generation becomes a photo on its first successful publication. A cover flag
on an original, result or version keeps its pixels hidden until the required
reveal action. Input hashes in the stored declaration allow an updated cover
decision to apply to a reopened draft, including its reference images,
conditioning images, individual collage pieces and masks.

A running revision can include `active_job` with the current job's `state`
(`queued`, `admitting`, `running` or `canceling`) and `progress` from 0 to 100.
An optional `start_after` is `paused` or a scheduled timestamp. Absence of
this object means there is no current job visible to this caller. The
revision can still be running between steps. Use the revision status for
completion. Read Jobs for operational diagnostics.

## Storage, upgrades and proof

Back up the scenario database and managed blobs together. `step_picture`
holds the head, `step_revision` the immutable declaration, `step_run` the
cursor and `step_attempt` the operation and result of each attempt.
`step_result` and `step_pick` preserve the selected results.
`output_usage` records explicit keeps and last access. `output_claim`
connects selected cache files to revisions. Both cleanup paths protect kept
results, including shared references and prior versions. Permanently
emptying Trash releases only the erased revisions' claims. Another draft
or an explicit Keep continues to protect the file. An active render must
finish before the owner can erase its source.

Older named Looks are imported as tools with aliases. The Connect contract
preserves templates, named ports, timestamps and thumbnail references.
Archiving an alias prevents another import. Historical preset requests keep
their public IDs and attempts. The migration leaves an unavailable result in
history with a recovery message and omits the dead file reference. Previous
renderer versions receive separate identities. The import reads legacy tables
only if they exist. Permanently erasing an imported picture also erases
its legacy receipt so recovery cannot recreate it.

The [executable rules](../../core/Steps.lean) and
[shared vectors](../../core/vectors.json) cover dependency changes, cleanup
and maker selection. Run the following from the scenario directory with a
test home and synthetic data.

```sh
python3 -B core/check_steps.py
node core/replay.mjs
cd api
go test ./internal/steps ./handlers/steps ./handlers/api/recipes ./handlers/looks ./internal/cleanup
```

The restart fixture interrupts a five-step picture after the third job has
been accepted. It reopens the file-backed database, checks the branch and
version history, and applies a one-byte cache budget. The model double edits
real pixels in the durable queue. Model quality and machine speed are
separate measurements. The overlay checks run an unchanged control and
then independently remove shared reference protection, revision claims,
instant edit receipts and seed zero. A compile error cannot count as
detecting a fault.
