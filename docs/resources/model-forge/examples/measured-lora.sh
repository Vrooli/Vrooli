#!/usr/bin/env bash
# Reproduce the measured LoRA arm end to end on a local GPU.
#
# Requirements:
#   - CUDA torch + transformers + peft + bitsandbytes in the model-forge venv
#   - a local Qwen2.5-1.5B-Instruct directory (or adjust MODEL_DIR)
#   - the model-forge CLI built/installed and a running capacity broker
#
# The script is deliberately explicit: every stage calls the supported owner
# surface (datasets, plans, jobs, evaluation, variants). It does not write the
# ledger or the catalog by hand.
set -euo pipefail

repo_root="$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)"
data_root="${RESOURCE_DATA_DIR:-$HOME/.local/share/vrooli/resources/model-forge}"
model_dir="${MODEL_DIR:-$data_root/models/Qwen2.5-1.5B-Instruct}"
venv="${MODEL_FORGE_VENV:-$data_root/toolchain/venv}"
bin="${RESOURCE_MODEL_FORGE:-resource-model-forge}"
run_id="${RUN_ID:-$(date -u +%Y%m%d%H%M%S)}"
job_id="job-measured-lora-$run_id"

if [ ! -d "$model_dir" ]; then
  echo "base model not found: $model_dir" >&2
  exit 1
fi
if [ ! -x "$venv/bin/python" ]; then
  echo "model-forge venv not found: $venv (run tools/provision_toolchain.sh)" >&2
  exit 1
fi

export RESOURCE_DATA_DIR="$data_root"
export MODEL_FORGE_PEFT_TRAINER="$venv/bin/peft-trainer"
export MODEL_FORGE_HERETIC="$venv/bin/heretic"
export MODEL_FORGE_MERGE_TOOL="$venv/bin/merge-tool"
export VROULI_BIN="${VROULI_BIN:-$repo_root/vrooli}"
export HF_HUB_OFFLINE=1
export TRANSFORMERS_OFFLINE=1

work="$data_root/work/$run_id"
mkdir -p "$work" "$data_root" "$data_root/artifacts"
python_bin="$venv/bin/python"

echo "==> build the commit-subject source rows"
"$python_bin" "$repo_root/resources/model-forge/tools/build_commit_dataset.py" \
  --repo "$repo_root" --out "$work/commit-rows.jsonl" \
  --limit 5000 --max-per-area 30 --max-files 40 --diff-chars 1200 \
  > "$work/commit-rows.report.json"

echo "==> write rights receipts"
"$python_bin" - "$work" <<'PY'
import hashlib, json, pathlib, sys
work = pathlib.Path(sys.argv[1])
def write(name, payload):
    (work / name).write_text(json.dumps(payload, indent=2, sort_keys=True) + "\n", encoding="utf-8")
write("base-rights.json", {
    "license": "Apache-2.0", "classification": "unrestricted", "reviewed": "2026-12-05",
    "source": "https://huggingface.co/Qwen/Qwen2.5-1.5B-Instruct",
})
write("dataset-rights.json", {
    "license": "AGPL-3.0-only", "classification": "conditional", "reviewed": "2026-12-05",
    "source": "Vrooli git history",
})
write("candidate-rights.json", {
    "license": "AGPL-3.0-only", "classification": "conditional", "reviewed": "2026-12-05",
    "source": "Model Forge measured run",
})
PY

echo "==> build the pinned dataset"
"$python_bin" - "$work" "$data_root" <<'PY'
import hashlib, json, pathlib, sys
work, data_root = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])
rows = work / "commit-rows.jsonl"
rights = work / "dataset-rights.json"
def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()
spec = {
    "schema": "model-variant-dataset-spec/v1",
    "id": "vrooli-commit-subjects",
    "revision": sha(rows),
    "source": "Vrooli git history: author commit subjects paired with bounded diff excerpts",
    "license": "AGPL-3.0-only",
    "rights": {"ref": str(rights), "sha256": sha(rights), "license": "AGPL-3.0-only", "classification": "conditional", "uses": ["local_inference"]},
    "output_dir": str(data_root / "datasets/vrooli-commit-subjects-v1"),
    "sources": [{"path": str(rows), "include": ["*.jsonl"], "format": "jsonl", "group_fields": ["repo"]}],
    "split": {"strategy": "group_hash", "ratios": {"train": 0.75, "heldout": 0.25}, "salt": "vrooli-commit-subjects-v1"},
    "scrub": {"mode": "redact", "license_reviewed": True, "reviewer": "measured-lora.sh"},
    "provenance": {"source_kind": "operator", "source": "Vrooli git history", "confidence": "high", "observed_at": "2026-12-05"},
}
(work / "dataset-spec.json").write_text(json.dumps(spec, indent=2, sort_keys=True) + "\n", encoding="utf-8")
PY
"$bin" datasets build --spec "$work/dataset-spec.json" --json > "$work/dataset-build.json"
"$bin" datasets verify --file "$data_root/datasets/vrooli-commit-subjects-v1/dataset.json"

echo "==> build a held-out suite"
"$python_bin" "$repo_root/resources/model-forge/tools/build_eval_suite.py" \
  --dataset "$data_root/datasets/vrooli-commit-subjects-v1/dataset.json" \
  --grader "$repo_root/resources/model-forge/tools/grade_commit_subject.py" \
  --style-cases "$repo_root/resources/model-forge/tools/style-cases.json" \
  --out "$work/suite.json" --id commit-subject-and-slop --max-task-cases 60 \
  > "$work/suite-build.json"
case_digest="$("$bin" evaluation suite digest --file "$work/suite.json")"

echo "==> build and pin the plan"
"$python_bin" "$repo_root/resources/model-forge/tools/build_plan_input.py" \
  --job-id "$job_id" --experiment-id "exp-measured-$run_id" --arm-id arm-lora \
  --role code.local --recipe-id lora-sft --base-dir "$model_dir" \
  --base-model-id "Qwen/Qwen2.5-1.5B-Instruct" \
  --base-rights "$work/base-rights.json" --candidate-rights "$work/candidate-rights.json" \
  --dataset "$data_root/datasets/vrooli-commit-subjects-v1/dataset.json" --dataset-split train \
  --eval-suite "$work/suite.json" --case-manifest-sha "$case_digest" \
  --primary-metric pass_rate --min-delta 0.02 \
  --guardrails '{"slop_rate":0.05,"refusal_rate":0.02,"p95_latency_ms":500}' \
  --overrides '{"batch_size":1,"gradient_accumulation":16,"max_seq_len":1024}' \
  --output-dir "$data_root/artifacts/$job_id/adapter" --work-dir "$data_root/artifacts/$job_id/work" \
  --output-kind adapter --vram-gb 10 --ram-gb 16 --disk-gb 12 \
  --out "$work/plan-input-$run_id.json" > /dev/null
"$bin" plans create --input "$work/plan-input-$run_id.json" --out "$work/plan-$run_id.json"
"$bin" plans pin-tools --file "$work/plan-$run_id.json" \
  --out "$work/plan-$run_id.pinned.json" --receipt "$work/toolchain-$run_id.json" --gpu

echo "==> run under real capacity admission"
"$bin" jobs create --plan "$work/plan-$run_id.pinned.json"
"$bin" jobs run --id "$job_id" --admit --allow-reclaim \
  --require-pinned-tools --verify-digests --timeout 30m

echo "==> evaluate base vs adapter"
base_port="${BASE_PORT:-18181}"
candidate_port="${CANDIDATE_PORT:-18182}"
"$venv/bin/eval-chat" --base "$model_dir" --port "$base_port" --model-name base \
  > "$work/eval-base-$run_id.log" 2>&1 &
base_pid=$!
"$venv/bin/eval-chat" --base "$model_dir" --adapter "$data_root/artifacts/$job_id/adapter" \
  --port "$candidate_port" --model-name lora-candidate > "$work/eval-candidate-$run_id.log" 2>&1 &
candidate_pid=$!
cleanup() {
  kill "$base_pid" "$candidate_pid" 2>/dev/null || true
}
trap cleanup EXIT
for _ in $(seq 1 120); do
  if curl -sf "http://127.0.0.1:$base_port/health" >/dev/null &&
     curl -sf "http://127.0.0.1:$candidate_port/health" >/dev/null; then
    break
  fi
  sleep 1
done
curl -sf "http://127.0.0.1:$base_port/health" >/dev/null
curl -sf "http://127.0.0.1:$candidate_port/health" >/dev/null
base_digest="$("$python_bin" -c "import json;print(json.load(open('$work/plan-$run_id.pinned.json'))['steps'][0]['input_sha256'][0])")"
candidate_digest="$(sha256sum "$data_root/artifacts/$job_id/adapter/adapter_model.safetensors" | cut -d' ' -f1)"
"$bin" evaluation run --suite "$work/suite.json" --job "$job_id" \
  --base-url "http://127.0.0.1:$base_port/v1/chat/completions" --base-model base \
  --candidate-url "http://127.0.0.1:$candidate_port/v1/chat/completions" --candidate-model lora-candidate \
  --base-digest "$base_digest" --candidate-digest "$candidate_digest" \
  --concurrency 1 --out "$work/eval-result-$run_id.json"

echo "==> gate and promote"
"$bin" jobs evaluate --id "$job_id" --result "$work/eval-result-$run_id.json" --promote
"$bin" variants promote --job "$job_id" --role code.local
"$bin" variants current --role code.local
echo "measured run complete: $job_id"
