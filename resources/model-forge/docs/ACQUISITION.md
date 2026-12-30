# Base acquisition

Training needs a base artifact. The control plane does not download one: a
plan pins files that already exist, and an engine refuses to fetch anything at
run time. `tools/acquire_base.py` is the missing acquisition adapter between
"operator wants a model" and "a plan can pin it".

## Contract

```bash
python resources/model-forge/tools/acquire_base.py \
  --repo Qwen/Qwen2.5-Coder-3B-Instruct \
  --revision main \
  --out "$RESOURCE_DATA_DIR/models/qwen2.5-coder-3b-instruct" \
  --license Apache-2.0 \
  --classification unrestricted \
  --evidence-url https://huggingface.co/Qwen/Qwen2.5-Coder-3B-Instruct \
  --max-bytes 8000000000 \
  --allow-network
```

The adapter:

- resolves a floating ref (`main`) to an exact commit and records both;
- downloads only the declared include/exclude patterns;
- rejects symlinks and files outside the destination;
- checks the selected files' upstream sizes against `--max-bytes` before
  starting a transfer and refuses an unknown size when a limit is set;
- stages beside the destination, verifies the selected files, checks the
  downloaded payload against the budget again, and publishes the complete
  directory by rename. Ordinary download and validation errors clear staging;
- writes `rights.json` and `acquisition-receipt.json` **inside** the snapshot,
  so the plan pins the provenance and rights evidence with the weights;
- defaults to offline cache-only; `--allow-network` is an explicit acquisition
  decision.

The receipt schema is `model-variant-acquisition-receipt/v1` and records the
repo, requested revision, resolved revision, file digests, sizes, total bytes,
license, classification, evidence URL, and tool versions.

Re-verify a snapshot without the network:

```bash
python resources/model-forge/tools/acquire_base.py   --out "$RESOURCE_DATA_DIR/models/qwen2.5-coder-3b-instruct" --verify --json
```

It re-hashes every receipt entry, rejects a file outside the snapshot root or a
symlink, and reports any size, digest, or total mismatch.

## What it does not do

- It does not decide readiness, compatibility, or serving.
- It does not install into a serving resource. `image-tools` still owns image
  model acquisition and adapter import; Ollama still owns its own inventory.
- It does not silently use a mutable tag. A plan pins the resolved files by
  digest, and `plans pin-tools`/`jobs run --verify-digests` re-check them.

## Selecting one precision

The [image LoRA example](../../../docs/resources/model-forge/examples/image-lora.sh)
loads the standard Diffusers filenames for DreamShaper 8. It excludes the
unused `*.fp16.safetensors` alternatives from that repository. At revision
`a7e52b98680b1ba8ff7bce97c7f9f2e2e5337917` this saves 2,740,621,078 bytes.
The filter applies only to that base. Other repositories may require their
own precision or naming convention.

## Verified example

The commit-risk run acquired
`Qwen/Qwen2.5-Coder-3B-Instruct@488639f1ff808d1d3d0ba301aef8c11461451ec5`
(11 files, 6,183,463,766 bytes) into the managed root. The plan pinned every
file plus the acquisition receipt and rights receipt, so the base identity is
auditable from the plan alone.
