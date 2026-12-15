# Book art and print preparation

Image Tools owns the book-art generation presets and the deterministic
`print_prep` pixel operation. Their capability declarations live in
`api/internal/capability/manifests.seed.json`; generated catalogs and CLI
commands are derived from that file. Preset operation ids are
`book_art_line_art`, `book_art_picture_book`, `book_art_comic_ink`,
`book_art_cookbook`, `book_art_cover_art`, `book_art_cover`, and
`book_art_illustration`.

Book-art presets omit a hardcoded model: they inherit the operation's
best-fit installed model from `image-tools models select text_to_image --json`
(GPU-fit quality tiers outrank CPU fallbacks; on the 2026-12-15 host this is
the installed, recommended Apache-2.0 `flux-2-klein-4b`). Sampling defaults
(steps/cfg) also come from the selected model rather than the old SDXL-era
preset constants. Cover and illustration style recipes, routes and seeded form
prompts live in `packages/asset-generation`; lower-powered agents use these
presets + image-tools, while capable agents may use the programmatic-vector
route for geometric/typographic/diagrammatic work. Live typography is always
composed separately in Book Studio.

Each preset wraps the caller's subject prompt in a compositional/style block,
supplies a negative prompt, a 1024px canvas, a sampling step count, a fixed
default seed, and an ordered post-step declaration. Supplying a nonzero seed
overrides the fixed default. Book producers should derive a stable per-figure
seed from their own immutable figure record and pass it explicitly; reusing the
preset seed for every figure is deterministic but produces the same stochastic
starting state. Prompts reserve cover title space and prohibit generated
lettering; typeset copy remains outside the image.

## Consumer route

The one-command path submits the durable recipe, waits for all three stages,
downloads the final PNG, and reports its placed pixel size, DPI, resolved print
parameters, and stage receipt:

```bash
image-tools ai book-art-picture-book \
  --prompt "A fox reading beneath a winter apple tree" \
  --width-in 8.25 --height-in 8.25 \
  --wait --out fox-book-art.png
```

Use `--operation-id <uuid>` when the caller needs retry-safe submission. The
CLI refuses to save a result unless its pixel dimensions match the placed size
at 300 DPI and the PNG resolution metadata is at least 300 DPI.

For a durable API integration, call `POST /api/v1/recipes` with a stable UUID
`operation_id`, one of the `book_art_*` `preset_id`s, typed `AIParams` JSON in
`params`, and the physical trim box in `width_in` and `height_in`. The durable
recipe snapshots the caller parameters, policy-forced request, and effective
preset expansion; it then advances native AI generation, declared 2× upscale,
and typed print preparation through the existing admission and job owners.
Generation and post-step AI children are constrained to local-only fallback,
BYOK disabled, and reclaim disabled. Read progress and each retained child
attempt at `GET /api/v1/recipes/{id}`. A failed child stage can be retried
explicitly at `POST /api/v1/recipes/{id}/stages/{stage}/retry`; each retry gets
a new child operation UUID while preserving the saved inputs and parameters.

Consumers that need a single operation can still submit the `book_art_*` AI
`POST /api/v1/ops/print_prep/jobs`; it accepts a stable UUID, managed `input_ref`,
and typed `OpParams` with the trim box, DPI, ink mode, and threshold. The recipe
path removes the manual blob handoff for the declared `upscale → print_prep`
post-steps.

`print_prep` trims to the requested aspect ratio using `gravity` (center by
default), resamples with Lanczos to the exact physical box, writes a PNG
`pHYs` chunk for the requested DPI, and reports the fraction of output pixels
that carry ink. In `1bit` mode, non-paper pixels become black with source alpha;
paper pixels become transparent. The PNG uses RGBA storage as a transport for
this binary ink mask, so it is 1-bit in visual semantics, not in PNG bit depth.
`colour` mode preserves colour and alpha. The operation rejects missing trim
dimensions, DPI outside 72–1200, and output boxes above 100 million pixels.

## Current orchestration boundary

The backend recipe API now snapshots and advances the declared post-steps,
records child job lineage and retry attempts, and reconciles active recipes
after native jobs recover. The image-tools Create panel routes all five presets through the durable recipe
workflow. It asks for physical trim dimensions, shows the three retained stages,
restores the active recipe after reload using browser-stored idempotency metadata,
and offers explicit retry for a failed stage. The visible stage state comes from
recipe readback rather than one child job subscription. The `runs/niche-book-production-20261123/production`
book engine should record the resulting artifact hash, model, expanded prompt,
explicit seed, rights, alt text, and resolved print-prep report in its own
figure manifest.

Model selection and generation provenance are recorded per recipe: the caller
should query `image-tools models select text_to_image --json` before a run and
retain the selected model, prompt, negative, seed, output hash and resolved
print-prep metrics in the figure manifest. `print_prep` accepts each preset's
declared `colour` or `1bit` ink mode; colour and 1-bit presets now both advance
through the durable generate → upscale → print_prep recipe.
