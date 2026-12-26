#!/usr/bin/env bash
# Reproduce the measured image-LoRA arm end to end on a local GPU.
#
# The run:
#   1. synthesizes an owned concept dataset from a pinned diffusion base;
#   2. builds a rights-pinned dataset with explicit train/held-out splits and
#      every image file pinned into the split;
#   3. trains a diffusers LoRA through the normal plan/job/capacity surface;
#   4. evaluates base vs adapter with CLIP concept fidelity on held-out
#      references and trigger prompts;
#   5. gates, promotes, and produces the image-tools import handoff.
#
# Requirements:
#   - CUDA torch, diffusers, transformers, peft, and safetensors in the venv
#   - a local diffusers base such as DreamShaper 8 under the managed root
#   - the model-forge CLI and a reachable capacity broker
#
# The operator still owns the image-tools readiness flip. This script produces
# the proof; it never edits the adapter seed or sets ready=true.
set -euo pipefail

repo_root="$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)"
data_root="${RESOURCE_DATA_DIR:-$HOME/.local/share/vrooli/resources/model-forge}"
venv="${MODEL_FORGE_VENV:-$data_root/toolchain/venv}"
bin="${RESOURCE_MODEL_FORGE:-resource-model-forge}"
base_dir="${BASE_DIR:-$data_root/models/dreamshaper-8}"
base_model_id="${BASE_MODEL_ID:-Lykon/dreamshaper-8}"
run_id="${RUN_ID:-$(date -u +%Y%m%d%H%M%S)}"
job_id="job-image-lora-$run_id"
work="$data_root/work/image-lora-$run_id"
dataset_id="ceramic-fox-concept-$run_id"
output_dir="$data_root/artifacts/$job_id"

image_tools_bin="${IMAGE_TOOLS_BIN:-}"

if [ ! -d "$base_dir" ]; then
  echo "==> acquiring the diffusion base (BASE_DIR=$base_dir)"
  "$venv/bin/python" "$repo_root/resources/model-forge/tools/acquire_base.py" \
    --repo "${BASE_REPO:-Lykon/dreamshaper-8}" --revision main --out "$base_dir" \
    --license CreativeML-OpenRAIL-M --classification conditional \
    --evidence-url "https://huggingface.co/${BASE_REPO:-Lykon/dreamshaper-8}" \
    --max-bytes 9000000000 --allow-network --json
fi
if [ ! -x "$venv/bin/python" ]; then
  echo "model-forge venv not found: $venv (run tools/provision_toolchain.sh)" >&2
  exit 1
fi

export MODEL_FORGE_IMAGE_LORA_TRAINER="$venv/bin/image-lora-trainer"
export VROOLI_BIN="${VROOLI_BIN:-$repo_root/vrooli}"
export HF_HUB_OFFLINE=1
export TRANSFORMERS_OFFLINE=1
export RESOURCE_DATA_DIR="$data_root"
mkdir -p "$work" "$data_root/datasets" "$data_root/artifacts"

python_bin="$venv/bin/python"

echo "==> synthesize the owned concept dataset"
"$python_bin" "$repo_root/resources/model-forge/tools/build_image_dataset.py" \
  --base "$base_dir" \
  --prompt "a matte ceramic fox figurine with cobalt-blue geometric markings, standing on warm linen, soft studio product photograph, shallow depth of field" \
  --train-caption "a photo of sks figurine" \
  --concept "matte ceramic fox figurine with cobalt blue geometric markings" \
  --trigger sks --count 40 --holdout 8 --steps 30 \
  --out "$work/concept" > "$work/concept-summary.json"

echo "==> write rights receipts"
"$python_bin" - "$work" "$base_dir" <<'PY'
import json, pathlib, sys
work, base_dir = pathlib.Path(sys.argv[1]), sys.argv[2]
def write(name, payload):
    (work / name).write_text(json.dumps(payload, indent=2, sort_keys=True) + "\n", encoding="utf-8")
write("base-rights.json", {
    "license": "CreativeML-OpenRAIL-M", "classification": "conditional", "reviewed": "2026-12-05",
    "source": "pinned diffusion base", "notes": [f"base snapshot: {base_dir}"],
})
write("candidate-rights.json", {
    "license": "CreativeML-OpenRAIL-M", "classification": "conditional", "reviewed": "2026-12-05",
    "source": "model-forge image LoRA run", "notes": ["trained only on locally synthesized images"],
})
PY

echo "==> build the pinned dataset"
"$python_bin" - "$work" "$data_root" "$dataset_id" <<'PY'
import hashlib, json, pathlib, sys
work, data_root, dataset_id = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2]), sys.argv[3]
concept = work / "concept"
def sha(path): return hashlib.sha256(pathlib.Path(path).read_bytes()).hexdigest()
train, holdout, rights = concept / "train.jsonl", concept / "holdout.jsonl", concept / "rights.json"
revision = hashlib.sha256((sha(train) + sha(holdout)).encode()).hexdigest()
spec = {
    "schema": "model-variant-dataset-spec/v1", "id": dataset_id, "revision": revision,
    "source": "Locally synthesized concept images from a pinned diffusion base",
    "license": "CreativeML-OpenRAIL-M",
    "rights": {"ref": str(rights.resolve()), "sha256": sha(rights), "license": "CreativeML-OpenRAIL-M",
               "classification": "conditional", "uses": ["local_inference", "redistribute_derivative"]},
    "output_dir": str((data_root / "datasets" / f"{dataset_id}-v1").resolve()),
    "sources": [{"path": str(concept), "include": ["train.jsonl", "holdout.jsonl"], "format": "jsonl"}],
    "pin_fields": ["image"],
    "split": {"strategy": "row_hash", "ratios": {"train": 0.8333, "heldout": 0.1667}, "field": "split", "salt": dataset_id},
    "scrub": {"mode": "redact", "license_reviewed": True, "reviewer": "image-lora.sh"},
    "provenance": {"source_kind": "operator", "source": "locally synthesized concept references", "confidence": "high", "observed_at": "2026-12-05"},
    "notes": ["Captions bind the concept to the sks trigger; images are model-generated and inherit the base license."],
}
(work / "dataset-spec.json").write_text(json.dumps(spec, indent=2, sort_keys=True) + "\n", encoding="utf-8")
print((data_root / "datasets" / f"{dataset_id}-v1" / "dataset.json").resolve())
PY
"$bin" datasets build --spec "$work/dataset-spec.json" --json > "$work/dataset-build.json"
dataset_path="$data_root/datasets/$dataset_id-v1/dataset.json"
"$bin" datasets verify --file "$dataset_path"

echo "==> build the image evaluation suite"
"$python_bin" - "$work/concept/suite.json" "$work/suite.json" <<'PY'
import hashlib, json, pathlib, sys
source, out = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])
suite = json.loads(source.read_text(encoding="utf-8"))
prompts = [
    "a photo of sks", "sks", "a photo of sks on a wooden table", "a close-up of sks",
    "sks in a sunlit garden", "a museum display of sks", "sks next to a coffee cup", "a cinematic shot of sks",
]
for case, prompt in zip(suite["cases"], prompts):
    case["prompt"] = prompt
suite["case_manifest_sha256"] = hashlib.sha256(
    json.dumps(suite["cases"], sort_keys=True, separators=(",", ":")).encode()
).hexdigest()
suite["revision"] = hashlib.sha256(json.dumps(suite["cases"], sort_keys=True).encode()).hexdigest()
out.write_text(json.dumps(suite, indent=2) + "\n", encoding="utf-8")
print(suite["case_manifest_sha256"])
PY
case_digest="$("$python_bin" -c "import json,sys;print(json.load(open('$work/suite.json'))['case_manifest_sha256'])")"

echo "==> build and pin the plan"
"$python_bin" "$repo_root/resources/model-forge/tools/build_plan_input.py" \
  --job-id "$job_id" --experiment-id "exp-image-lora-$run_id" --arm-id arm-lora \
  --role image.local.character --recipe-id image-lora-sft \
  --base-dir "$base_dir" --base-model-id "$base_model_id" \
  --base-rights "$work/base-rights.json" --candidate-rights "$work/candidate-rights.json" \
  --dataset "$dataset_path" --dataset-split train \
  --eval-suite "$work/suite.json" --case-manifest-sha "$case_digest" \
  --primary-metric concept_similarity --min-delta 0.02 \
  --guardrails '{"diversity":0.2}' --guardrail-cases '{}' \
  --overrides '{"rank":16,"alpha":16,"dropout":0.05,"epochs":100,"learning_rate":0.0002,"batch_size":1,"gradient_accumulation":4,"max_seq_len":77,"max_steps":900,"resolution":512,"architecture":"sd15","target_modules":["to_q","to_k","to_v","to_out.0"]}' \
  --output-dir "$output_dir/adapter" --work-dir "$output_dir/work" \
  --output-kind adapter --output-format safetensors \
  --vram-gb 8 --ram-gb 16 --disk-gb 6 \
  --out "$work/plan-input.json" > /dev/null
"$bin" plans create --input "$work/plan-input.json" --out "$work/plan.json"
"$bin" plans pin-tools --file "$work/plan.json" --out "$work/plan.pinned.json" \
  --receipt "$work/toolchain.json" --gpu

echo "==> train under capacity admission"
"$bin" jobs create --plan "$work/plan.pinned.json"
"$bin" jobs run --id "$job_id" --admit --allow-reclaim --require-pinned-tools --verify-digests --timeout 45m

echo "==> evaluate base vs adapter"
base_digest="$("$python_bin" -c "import json;print(json.load(open('$work/plan.pinned.json'))['steps'][0]['input_sha256'][0])")"
candidate_digest="$(sha256sum "$output_dir/adapter/pytorch_lora_weights.safetensors" | awk '{print $1}')"
"$python_bin" "$repo_root/resources/model-forge/tools/image_lora_eval.py" \
  --base "$base_dir" --adapter "$output_dir/adapter" --suite "$work/suite.json" \
  --out "$output_dir/eval.json" --images-dir "$output_dir/eval-images" \
  --job "$job_id" --base-digest "$base_digest" --candidate-digest "$candidate_digest" \
  --case-manifest-sha "$case_digest"

echo "==> gate and promote"
"$bin" jobs evaluate --id "$job_id" --result "$output_dir/eval.json" --promote
"$bin" variants promote --job "$job_id" --role image.local.character
"$bin" variants current --role image.local.character

echo "==> produce the image-tools handoff"
"$bin" variants adapter-manifest --role image.local.character --architecture sd15
handoff_dir="$data_root/catalog/serving/image.local.character-image-tools"
handoff="$handoff_dir/image-adapter-handoff.json"
echo "handoff: $handoff"
echo "operator import: image-tools adapters import-bundle $handoff"

echo "==> write the GPU execution proof (operator attestation still required)"
proof_operator="${PROOF_OPERATOR:-agent:model-forge-runner}"
"$python_bin" "$repo_root/resources/model-forge/tools/image_adapter_proof.py" \
  --adapter-id "model-forge-$job_id" --architecture sd15 \
  --output "$output_dir/eval-images/candidate/case-000.png" \
  --command "python resources/model-forge/tools/image_lora_eval.py --base $base_dir --adapter $output_dir/adapter --suite $work/suite.json --job $job_id" \
  --out "$handoff_dir/adapter-execution-proof.json" --operator "$proof_operator" \
  --note "Agent-run GPU generation; an operator must still attest readiness and flip the seed."
echo "operator step: review $handoff_dir/adapter-execution-proof.json, then run image-tools adapters attest-readiness"

if [ -n "$image_tools_bin" ]; then
  echo "==> import into image-tools (ready stays false)"
  "$image_tools_bin" adapters import-bundle "$handoff" --json --wait
fi

echo
echo "image LoRA run complete: $job_id"
echo "evidence: $output_dir/eval.json"
echo "operator step: run the attended image-tools readiness proof and flip ready only after reviewing it"
