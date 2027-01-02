# Storage and retention

Model Forge owns transformation **state and evidence**, not a serving model
store. Every durable or large path it writes is declared in
[`../resource.json`](../resource.json) under `storage.entries`; the data root is
the standard resource root (`$RESOURCE_DATA_DIR`, default
`~/.local/share/vrooli/resources/model-forge`).

## Managed layout

| Entry | Class | Regenerable | What lives here |
|---|---|---|---|
| `ledger` | `state` | no | Immutable plans, job events, results, and run evidence |
| `artifacts` | `data` | no | Plan outputs for new jobs, run receipts, logs, prune receipts |
| `catalog` | `state` | no | Variant catalog, promotion receipts, serving projections |
| `datasets` | `data` | no | Rights-pinned dataset manifests and split rows |
| `adapters` | `data` | no | Promoted text-adapter records |
| `experiments` | `state` | no | Experiment manifests and comparison receipts |
| `leases` | `state` | no | Active capacity/disk leases used by admission |
| `workers` | `state` | no | Shared-root worker registrations |
| `assignments` | `state` | no | Job-to-worker assignments |
| `transfer` | `data` | no | Content-addressed worker uploads and result manifests |
| `work` | `state` | yes | Plan inputs, dataset source rows, suites, logs, smoke output |
| `models` | `data` | no | Local base-model inputs and plan-pinned acquisition and rights receipts |
| `toolchain` | `cache` | yes | Pinned Python venv and HF→GGUF converter source |
| `qualification` | `data` | no | Measured evidence bundle: receipts, adapters, promoted artifact |

`models` is not a serving store. A serving owner (Ollama, llama.cpp, image-tools)
owns its own model store; Model Forge only holds the exact input it needs to
train or evaluate.

## Where new outputs go

A plan's output must be inside a declared disk path. For new runs:

- adapters and merged models: `<data>/artifacts/<job-id>/...`
- datasets: `<data>/datasets/<dataset-id>/`
- transient plan inputs, suites, and logs: `<data>/work/<run-id>/`
- remote worker inputs and materialized plans: `<data>/work/remote/<job-id>/`
- remote worker uploads and result manifests: `<data>/transfer/{blobs,results}/`
- base-model inputs: `<data>/models/<model-name>/`

`../../../docs/resources/model-forge/examples/measured-lora.sh` follows this layout. `../../../docs/resources/model-forge/examples/walkthrough.sh`
uses a temporary directory deliberately: it is a contract demo with fake
engines, not durable evidence.

Do not write transformation output to `$HOME`, `/tmp`, the repository source
tree, or `~/.vrooli/opt`. Those are not declared storage surfaces.

## Retention

```bash
# Report every declared entry, its size, and any undeclared top-level path.
resource-model-forge storage audit

# Preview or remove known regenerable intermediates:
#   *.merged directories, *.f16.gguf files, and smoke-* outputs.
resource-model-forge storage prune
resource-model-forge storage prune --confirm
```

`storage prune --confirm` writes `artifacts/storage-prune-receipt.json` with the
deleted paths and byte count. It does not touch `modules`/`toolchain` caches,
promoted variants, the qualification evidence bundle, or the `transfer` store.
A collected transfer artifact is retained under `artifacts/`; the transfer blob
is then safe to delete manually.

The preview's `candidate_bytes` counts logical file lengths before any removal.
The audit's `regenerable` field describes reconstruction. Only the prune
preview identifies candidate paths. In particular, the base-model weights
share a directory with receipts pinned by existing plans. Reacquiring weights
changes receipt timestamps and would break those pins.

The declared budgets and `max_age` values are the contract for Storage Manager
and the resource's own hygiene. Entries marked `regenerable: true` are safe to
reconstruct; entries marked `regenerable: false` are durable evidence and must
not be pruned by age.

## Measured qualification bundle

The first measured GPU qualification lives at:

```
<data>/qualification/measured-v1/
```

It preserves:

- the ledger, catalog, datasets, experiments, adapters, and run receipts;
- the promoted `abliterate-s05` model and the LoRA/QLoRA adapters;
- `evidence/receipts/` with the receipt for every unpromoted or rejected arm;
- `evidence/gc-receipt.json` recording exactly what was pruned and why.

Historical receipts still contain the original `~/.vrooli/opt/model-forge/lab`
absolute paths. Compatibility symlinks resolve those paths into the managed
root:

```
~/.vrooli/opt/model-forge/lab      -> <data>/qualification/measured-v1
~/.vrooli/opt/model-forge/models   -> <data>/models
~/.vrooli/opt/model-forge/venv     -> <data>/toolchain/venv
```

Those symlinks are pointers only. The bytes are all under the declared resource
root. The qualification bundle is about **3.0 GiB**; the base-model cache is
about **2.9 GiB**; the toolchain is about **0.7 GiB** (including the pinned
llama.cpp quantizer release); the qualified F16 and Q4_K_M exports, the
measured adapters, and their receipts are about **4.0 GiB** under `artifacts/`.
The total at that qualification was **10.5 GiB** with no undeclared top-level paths. The earlier
unmanaged workspace was 37 GiB.

A qualified export is a durable artifact, not an intermediate. Duplicate
exports, `*.merged` staging directories, failed export outputs, and temporary
distributed-worker demo artifacts are removed after their receipts are copied to
`qualification/measured-v1/evidence/` and a prune receipt is written. Adapter
training leaves resumable optimizer state under `adapter/.checkpoints`; the
artifact pin excludes dot-directories, so that state is removed after the run and
recorded in `artifacts/checkpoint-prune-receipt.json` (1.4 GiB reclaimed in the
measured run). The
toolchain's `llama.cpp-b12224/build/bin` is a regenerable binary release copied
from the pinned llama.cpp artifact so the quantizer is self-contained under the
managed root.
