#!/usr/bin/env bash
# Reproduce the commit-file-risk production task on a local GPU.
#
# The task is objective and balanced: given one changed file in its commit
# context, return {"risk":"low|medium|high"}. Labels come from the documented
# rubric, not from the author's wording. The held-out suite is balanced across
# risk classes, so a model that always answers "medium" cannot pass.
#
# Requirements:
#   - the model-forge venv and CLI
#   - a reachable capacity broker
#   - either BASE_DIR already acquired, or network access to acquire it
set -euo pipefail

repo_root="$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)"
data_root="${RESOURCE_DATA_DIR:-$HOME/.local/share/vrooli/resources/model-forge}"
venv="${MODEL_FORGE_VENV:-$data_root/toolchain/venv}"
bin="${RESOURCE_MODEL_FORGE:-resource-model-forge}"
python_bin="$venv/bin/python"
run_id="${RUN_ID:-$(date -u +%Y%m%d%H%M%S)}"
job_id="job-commit-risk-$run_id"
work="$data_root/work/commit-risk-$run_id"
base_dir="${BASE_DIR:-$data_root/models/qwen2.5-coder-3b-instruct}"
base_model_id="${BASE_MODEL_ID:-Qwen/Qwen2.5-Coder-3B-Instruct}"
dataset_id="vrooli-commit-file-risk-$run_id"
output_dir="$data_root/artifacts/$job_id"

if [ ! -x "$venv/bin/python" ]; then
  echo "model-forge venv not found: $venv (run tools/provision_toolchain.sh)" >&2
  exit 1
fi
mkdir -p "$work" "$data_root/datasets" "$data_root/artifacts"

if [ ! -f "$base_dir/acquisition-receipt.json" ]; then
  echo "==> acquiring $base_model_id"
  "$python_bin" "$repo_root/resources/model-forge/tools/acquire_base.py" \
    --repo "$base_model_id" --revision main --out "$base_dir" \
    --license Apache-2.0 --classification unrestricted \
    --evidence-url "https://huggingface.co/$base_model_id" \
    --max-bytes 8000000000 --allow-network --json
fi
"$python_bin" "$repo_root/resources/model-forge/tools/acquire_base.py" --out "$base_dir" --verify --json > "$work/acquire-verify.json"

echo "==> build balanced commit-file-risk rows"
"$python_bin" "$repo_root/resources/model-forge/tools/build_commit_triage.py" \
  --repo "$repo_root" --out "$work/rows.jsonl" \
  --limit 3000 --max-files-per-commit 3 \
  --max-per-kind 4000 --max-per-risk 1200 --min-rows 300 \
  > "$work/rows-summary.json"

echo "==> write rights and build the pinned dataset"
"$python_bin" - "$work" "$data_root" "$dataset_id" "$repo_root" <<'PY'
import hashlib, json, pathlib, sys
work, data_root, dataset_id, repo_root = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2]), sys.argv[3], sys.argv[4]
def sha(path): return hashlib.sha256(pathlib.Path(path).read_bytes()).hexdigest()
rows = work / "rows.jsonl"
rights = work / "dataset-rights.json"
rights.write_text(json.dumps({
    "license": "AGPL-3.0-only", "classification": "conditional", "reviewed": "2026-12-05",
    "source": "Vrooli git history (owned repository)",
    "notes": ["Per-file diff excerpts from this repository; no third-party data."],
}, indent=2) + "\n", encoding="utf-8")
spec = {
    "schema": "model-variant-dataset-spec/v1", "id": dataset_id, "revision": sha(rows),
    "source": "Vrooli git history: per-file diff excerpts with a deterministic risk rubric",
    "license": "AGPL-3.0-only",
    "rights": {"ref": str(rights.resolve()), "sha256": sha(rights), "license": "AGPL-3.0-only",
               "classification": "conditional", "uses": ["local_inference"]},
    "output_dir": str((data_root / "datasets" / f"{dataset_id}-v1").resolve()),
    "sources": [{"path": str(work), "include": ["rows.jsonl"], "format": "jsonl", "group_fields": ["commit"]}],
    "split": {"strategy": "group_hash", "ratios": {"train": 0.8, "heldout": 0.2}, "salt": dataset_id},
    "scrub": {"mode": "redact", "license_reviewed": True, "reviewer": "commit-risk.sh"},
    "provenance": {"source_kind": "operator", "source": "Vrooli git history", "confidence": "high", "observed_at": "2026-12-05"},
    "notes": ["Labels are derived from the documented risk rubric, not from commit subjects.",
              "Held-out splits are grouped by commit so one commit cannot leak across splits."],
}
(work / "dataset-spec.json").write_text(json.dumps(spec, indent=2, sort_keys=True) + "\n", encoding="utf-8")
print((data_root / "datasets" / f"{dataset_id}-v1" / "dataset.json").resolve())
PY
dataset_path="$data_root/datasets/$dataset_id-v1/dataset.json"
"$bin" datasets build --spec "$work/dataset-spec.json" --json > "$work/dataset-build.json"
"$bin" datasets verify --file "$dataset_path"

echo "==> build the balanced held-out suite"
"$python_bin" "$repo_root/resources/model-forge/tools/build_eval_suite.py" \
  --dataset "$dataset_path" --split heldout \
  --grader "$repo_root/resources/model-forge/tools/grade_commit_triage.py" \
  --no-style --id commit-file-risk --task-tag commit-file-triage \
  --max-task-cases 300 --balance-field risk --balance-per 100 --max-tokens 32 \
  --out "$work/suite.json" > /dev/null
case_digest="$("$bin" evaluation suite digest --file "$work/suite.json" --json | "$python_bin" -c 'import json,sys;print(json.load(sys.stdin)["case_manifest_sha256"])')"
echo "case manifest: $case_digest"

echo "==> write rights and build the plan"
cat > "$work/candidate-rights.json" <<'JSON'
{"license":"Apache-2.0","classification":"unrestricted","reviewed":"2026-12-05",
 "source":"model-forge commit-file-risk QLoRA run",
 "notes":["Derivative of the pinned Qwen2.5-Coder base trained only on this repository's git history."]}
JSON
"$python_bin" "$repo_root/resources/model-forge/tools/build_plan_input.py" \
  --job-id "$job_id" --experiment-id "exp-commit-risk-$run_id" --arm-id arm-qlora \
  --role review.local.commit-file-risk --recipe-id qlora-sft \
  --base-dir "$base_dir" --base-model-id "$base_model_id" \
  --base-rights "$base_dir/rights.json" --candidate-rights "$work/candidate-rights.json" \
  --dataset "$dataset_path" --dataset-split train \
  --eval-suite "$work/suite.json" --case-manifest-sha "$case_digest" \
  --primary-metric pass_rate --min-delta 0.05 --min-primary 0.80 \
  --guardrails '{}' --guardrail-cases '{}' \
  --overrides '{"rank":32,"alpha":32,"dropout":0.05,"epochs":2,"learning_rate":0.0001,"batch_size":1,"gradient_accumulation":8,"max_seq_len":1536,"quantization_bits":4,"target_modules":["q_proj","k_proj","v_proj","o_proj","gate_proj","up_proj","down_proj"]}' \
  --output-dir "$output_dir/adapter" --work-dir "$output_dir/work" \
  --output-kind adapter --output-format safetensors \
  --vram-gb 8 --ram-gb 16 --disk-gb 2 \
  --out "$work/plan-input.json" > /dev/null
"$bin" plans create --input "$work/plan-input.json" --out "$work/plan.json"
"$bin" plans pin-tools --file "$work/plan.json" --out "$work/plan.pinned.json" \
  --receipt "$work/toolchain.json" --gpu

echo "==> train under capacity admission"
export MODEL_FORGE_PEFT_TRAINER="$venv/bin/peft-trainer"
export VROOLI_BIN="${VROOLI_BIN:-$repo_root/vrooli}"
"$bin" jobs create --plan "$work/plan.pinned.json"
"$bin" jobs run --id "$job_id" --admit --allow-reclaim --require-pinned-tools --verify-digests --timeout 90m

echo "==> evaluate base vs adapter"
base_port="${BASE_PORT:-18191}"
candidate_port="${CANDIDATE_PORT:-18192}"
"$venv/bin/eval-chat" --base "$base_dir" --port "$base_port" --model-name base > "$work/eval-base.log" 2>&1 &
base_pid=$!
"$venv/bin/eval-chat" --base "$base_dir" --adapter "$output_dir/adapter" --port "$candidate_port" --model-name adapter > "$work/eval-adapter.log" 2>&1 &
candidate_pid=$!
cleanup() { kill "$base_pid" "$candidate_pid" 2>/dev/null || true; }
trap cleanup EXIT
for _ in $(seq 1 180); do
  if curl -sf "http://127.0.0.1:$base_port/health" >/dev/null 2>&1 &&
     curl -sf "http://127.0.0.1:$candidate_port/health" >/dev/null 2>&1; then
    break
  fi
  sleep 2
done
curl -sf "http://127.0.0.1:$base_port/health" >/dev/null
curl -sf "http://127.0.0.1:$candidate_port/health" >/dev/null
base_digest="$("$python_bin" -c "import json;print(json.load(open('$work/plan.pinned.json'))['steps'][0]['input_sha256'][0])")"
candidate_digest="$(sha256sum "$output_dir/adapter/adapter_model.safetensors" | awk '{print $1}')"
"$bin" evaluation run --suite "$work/suite.json" --job "$job_id" \
  --base-url "http://127.0.0.1:$base_port/v1/chat/completions" --base-model base \
  --candidate-url "http://127.0.0.1:$candidate_port/v1/chat/completions" --candidate-model adapter \
  --base-digest "$base_digest" --candidate-digest "$candidate_digest" \
  --concurrency 1 --out "$output_dir/eval.json"

echo "==> per-class summary"
"$python_bin" "$repo_root/resources/model-forge/tools/summarize_triage_eval.py" \
  --result "$output_dir/eval.json" --suite "$work/suite.json"

echo "==> gate and promote"
"$bin" jobs evaluate --id "$job_id" --result "$output_dir/eval.json" --promote
"$bin" variants promote --job "$job_id" --role review.local.commit-file-risk
"$bin" variants current --role review.local.commit-file-risk

echo
echo "commit-file-risk run complete: $job_id"
echo "evidence: $output_dir/eval.json"
echo "serving projection: $data_root/catalog/serving/review.local.commit-file-risk.json"
echo "operator step: review the per-class result and apply the projection through the serving owner"
