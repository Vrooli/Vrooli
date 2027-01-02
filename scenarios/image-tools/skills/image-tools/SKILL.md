---
name: "image-tools"
description: "Use Image Tools from the CLI to edit, generate, analyze, and prepare images; inspect the model and adapter catalog; wait on durable jobs; and govern storage without bypassing owner policy."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["images", "editing", "generation", "analysis", "models", "adapters", "jobs", "storage", "image-tools"]
  icon: "image"
  status: "active"
  revision: 1
  createdAt: "2026-12-05T00:00:00Z"
  updatedAt: "2026-12-05T00:00:00Z"
  requires:
    scenarios: ["image-tools", "storage-manager"]
    commands:
      - "image-tools ops list"
      - "image-tools ai list"
      - "image-tools jobs wait"
      - "image-tools models select"
      - "image-tools models list"
      - "image-tools adapters list"
      - "image-tools quality profiles"
      - "image-tools safety policy"
  origin:
    kind: "authored"
---
## Tools focus: Image Tools

Image Tools is the local image editing, generation, analysis, and preparation
scenario. Prefer its CLI over raw API calls: the CLI resolves the live instance,
carries typed parameters, and returns a durable job handle.

### Choose the right surface

- Deterministic, pure-Go work: `image-tools ops list`, then `image-tools ops run
  <operation> <input> --out <output>` (for example `resize`, `crop`, `convert`,
  `print_prep`, `canny`, `overlay`, `composite`). These do not download models.
  `overlay` text is watermark annotation, not a layout or typesetting surface.
- Model-backed generation or enhancement: `image-tools ai list`, then
  `image-tools ai <verb> <input> --prompt "..." --wait --out out.png`. Use
  `--explain` first to see which model and backend would run.
- Image-to-data analysis: `image-tools analyze probe|ocr|nsfw|duplicate|quality
  <input>`.
- Smart selection and masking: `image-tools select segment <input> --point 0.5,0.5
  --out mask.png`.
- Two-image comparison: `image-tools diff compare base.png candidate.png
  --mode perceptual --out heatmap.png`.
- Video jobs: `image-tools video <verb> <clip> [--params JSON]`.

### Durable jobs

Submissions return a job id. Block once instead of polling:

```bash
image-tools ai generate --prompt "a red bicycle" --wait --out bike.png
image-tools jobs get "$job_id"
image-tools jobs wait "$job_id"
image-tools jobs download "$job_id" --out result.png
```

`jobs wait` is the canonical block-once command. Use it after a submission that
did not already pass `--wait`. `jobs watch` streams progress when you need live
feedback. `jobs cancel` is best-effort and records the owner's terminal state.

### Models and adapters

Use the catalog to check the host before choosing a model. Ask before downloading new weights. A keep pin protects an installation from an explicit offload. The service never evicts installed weights on a timer.

```bash
image-tools models list
# host-aware preview
image-tools models select text_to_image --json
image-tools models explain text_to_image
image-tools models install "$model_id" --wait
image-tools models keep "$model_id"
image-tools adapters list --kind lora
image-tools adapters compatible --model "$model_id"
```

An adapter is only usable when it is enabled, installed, and compatible with the
selected base architecture. LoRA, ControlNet, and IP-Adapter are conditioning
modifiers; pass them with `--lora id[:scale]`, `--controlnet ...`, or
`--ip-adapter ...`. Never assert an adapter is ready on the operator's behalf:
readiness is an attended decision recorded by the owner.


### Book art, illustration and cover styles

`book_art_*` presets (line art, picture book, comic ink, cookbook, cover art, and the generic `book_art_cover` / `book_art_illustration`) omit a hardcoded model: they inherit `models select text_to_image` (installed best-fit; GPU quality tiers preferred) and the selected model's sampling defaults. Verify with `image-tools models select text_to_image --json` and `image-tools models explain book_art_cover` before a run. Do not pass an old checkpoint or SDXL-era step/CFG values unless you are deliberately overriding.

For cover and interior-illustration art direction, styles and seeded form prompts live in `packages/asset-generation` (`routes`, `styles`, `compose`). Choose image-tools for raster/painterly/photo/character art; programmatic SVG/Chrome or graphics-studio is a first-class route for geometric/typographic/diagram/ornament work. Live type is always composed separately in Book Studio — generated art must never contain lettering. Use `--width-in`/`--height-in` for the placed print box and retain the recipe receipt.

### Safety, rights, and storage

- Read the deployment policy before cloud or people-editing routes:
  `image-tools safety policy`.
- A request that leaves the machine (cloud provider or remote node) needs an
  explicit consent affirmation where the operation requires one. Local runs do
  not.
- Model weights, adapters, inputs, and outputs live under the scenario's
  declared storage roots. Do not copy weights into an ad-hoc directory. Use
  `models storage`, `models inventory`, `models strays`, and
  `models containment` to inspect ownership, and let the owner retention loop
  reclaim derived outputs.
- `models adopt-stray` and `models reclaim-stray` are explicit operator actions;
  inspect the finding with `models strays` first.

### Quality evidence

`image-tools quality profiles` lists the scoring profiles. `quality evaluate
<manifest>` scores an output set against reference metrics and regression
budgets; it writes an immutable report and exits non-zero on a budget breach
unless `--report-only` is supplied. Treat a failed budget as a model change
signal, not a reason to weaken the budget.

If a command is missing or its shape looks wrong, check `image-tools <group>
help` and the CLI manifest rather than shelling out to the API.
