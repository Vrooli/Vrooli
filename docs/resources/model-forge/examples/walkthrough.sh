#!/usr/bin/env bash
# End-to-end demonstration of the model-forge control plane using fake engines.
# It proves the contract, lineage, ledger, gate, and model card without a GPU.
set -euo pipefail

here="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
repo_root="$(git -C "$here" rev-parse --show-toplevel 2>/dev/null || echo "$here/../..")"
work="$(mktemp -d "${TMPDIR:-/tmp}/model-forge-demo.XXXXXX")"
if [ "${MODEL_FORGE_DEMO_KEEP:-}" = "1" ]; then
  echo "keeping demo directory: $work"
else
  trap 'rm -rf "$work"' EXIT
fi

bin="$work/resource-model-forge"
echo "==> building model-forge CLI"
(cd "$repo_root/resources" && GOWORK=off go build -o "$bin" ./model-forge/cli)

data="$work/data"
mkdir -p "$data/out" "$data/work"
printf 'base weights for the demo\n' > "$work/model.safetensors"
printf '{"messages":[{"role":"user","content":"summarize"},{"role":"assistant","content":"done"}]}\n' > "$work/train.jsonl"
printf '{"messages":[{"role":"user","content":"held out"},{"role":"assistant","content":"graded"}]}\n' > "$work/heldout.jsonl"
printf '{"license":"Apache-2.0","reviewed":"2026-12-04"}\n' > "$work/base-rights.json"
printf '{"license":"CC-BY-4.0","reviewed":"2026-12-04"}\n' > "$work/dataset-rights.json"
printf '{"license":"Apache-2.0","reviewed":"2026-12-04"}\n' > "$work/candidate-rights.json"

# Fake engines: they prove the argv contract without touching a model.
cat > "$work/fake-trainer" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
out=""
while [ $# -gt 0 ]; do
  case "$1" in
    --output) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$out"
printf 'adapter weights' > "$out/adapter_model.safetensors"
printf '{}' > "$out/adapter_config.json"
echo "fake-peft-trainer wrote $out" >&2
SH
printf '#!/usr/bin/env bash\necho "fake-heretic $*" >&2\nexit 0\n' > "$work/fake-heretic"
printf '#!/usr/bin/env bash\necho "fake-quantize $*" >&2\nexit 0\n' > "$work/fake-quantize"
chmod +x "$work/fake-trainer" "$work/fake-heretic" "$work/fake-quantize"

export MODEL_FORGE_PEFT_TRAINER="$work/fake-trainer"
export MODEL_FORGE_HERETIC="$work/fake-heretic"
export MODEL_FORGE_LLAMA_QUANTIZE="$work/fake-quantize"
export RESOURCE_DATA_DIR="$data"

python3 - "$work" "$data" <<'PY'
import hashlib, json, pathlib, sys
work, data = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])
def pin(path):
    body = path.read_bytes()
    return {"path": str(path), "sha256": hashlib.sha256(body).hexdigest(), "bytes": len(body)}
rights = lambda p: {"ref": str(p), "sha256": hashlib.sha256(p.read_bytes()).hexdigest(), "license": "Apache-2.0", "classification": "unrestricted", "evidence_url": "https://example.invalid/license", "uses": ["local_inference"]}
plan = {
  "job_id": "job-demo-lora",
  "experiment_id": "exp-demo-1",
  "arm_id": "arm-lora",
  "role": "code.local",
  "recipe_id": "lora-sft",
  "base": {
    "model_id": "Qwen/Qwen3-4B-Instruct",
    "source": "https://huggingface.co/Qwen/Qwen3-4B-Instruct",
    "revision": "0123456789abcdef0123456789abcdef01234567",
    "format": "safetensors",
    "files": [pin(work / "model.safetensors")],
    "rights": rights(work / "base-rights.json"),
  },
  "dataset": {
    "schema": "model-variant-dataset/v1",
    "id": "demo-traces",
    "revision": "0123456789abcdef0123456789abcdef01234567",
    "created_at": "2026-12-04T00:00:00Z",
    "source": "operator-owned demo traces",
    "license": "CC-BY-4.0",
    "rights": rights(work / "dataset-rights.json"),
    "splits": {
      "train": {"files": [pin(work / "train.jsonl")], "purpose": "training"},
      "heldout": {"files": [pin(work / "heldout.jsonl")], "purpose": "qualification"},
    },
    "scrub": {"pii_removed": True, "secrets_removed": True, "deduplicated": True, "license_reviewed": True, "reviewer": "demo"},
    "provenance": {"source_kind": "operator", "source": "demo", "confidence": "high", "observed_at": "2026-12-04"},
  },
  "dataset_split": "train",
  "evaluation": {
    "suite_id": "demo-heldout",
    "suite_revision": "89abcdef0123456789abcdef0123456789abcdef",
    "case_manifest_sha256": "e" * 64,
    "split": "heldout",
    "grader_revision": "fedcba9876543210fedcba9876543210fedcba98",
    "primary_metric": "pass_rate",
    "min_delta": 0.02,
    "guardrails": {"refusal_rate": 0.01},
  },
  "output": {"path": str(data / "out" / "candidate.safetensors"), "format": "safetensors", "kind": "adapter"},
  "capacity": {
    "ram_peak_bytes": 8589934592,
    "vram_peak_bytes": 12884901888,
    "gpu_required": True,
    "disk_paths": [
      {"path": str(data / "out"), "role": "candidate-output", "peak_bytes": 2147483648},
      {"path": str(data / "work"), "role": "checkpoints", "peak_bytes": 4294967296},
    ],
  },
  "rights": rights(work / "candidate-rights.json"),
  "base_rights": rights(work / "base-rights.json"),
  "seed": 42,
}
(work / "plan-input.json").write_text(json.dumps(plan, indent=2) + "\n")
(work / "dataset.json").write_text(json.dumps(plan["dataset"], indent=2) + "\n")
source_dir = work / "source"
source_dir.mkdir()
(source_dir / "rows.jsonl").write_text(
    '{"id":"a1","repo":"alpha","task_family":"fix","text":"alpha one"}\n'
    '{"id":"a2","repo":"alpha","task_family":"fix","text":"alpha two"}\n'
    '{"id":"b1","repo":"beta","task_family":"add","text":"beta one"}\n'
    '{"id":"c1","repo":"gamma","task_family":"docs","text":"gamma one"}\n'
)
dataset_spec = {
    "schema": "model-variant-dataset-spec/v1",
    "id": "built-demo",
    "revision": "0123456789abcdef0123456789abcdef01234567",
    "source": "operator demo traces",
    "license": "Apache-2.0",
    "rights": rights(work / "dataset-rights.json"),
    "output_dir": str(work / "built-dataset"),
    "sources": [{"path": str(source_dir), "include": ["*.jsonl"], "format": "jsonl", "group_fields": ["repo", "task_family"]}],
    "split": {"ratios": {"train": 0.5, "heldout": 0.5}, "salt": "demo"},
    "scrub": {"mode": "reject", "license_reviewed": True, "reviewer": "demo"},
    "provenance": {"source_kind": "operator", "source": "demo", "confidence": "high", "observed_at": "2026-12-04"},
}
(work / "dataset-spec.json").write_text(json.dumps(dataset_spec, indent=2) + "\n")
(work / "scan.jsonl").write_text('{"id":"x","repo":"alpha","text":"contact alice@example.com"}\n')
base_sha = plan["base"]["files"][0]["sha256"]
evaluation = {
  "schema": "model-variant-evaluation/v1",
  "job_id": plan["job_id"],
  "suite_id": plan["evaluation"]["suite_id"],
  "suite_revision": plan["evaluation"]["suite_revision"],
  "case_manifest_sha256": plan["evaluation"]["case_manifest_sha256"],
  "split": "heldout",
  "grader_revision": plan["evaluation"]["grader_revision"],
  "base_digest": base_sha,
  "candidate_digest": "5" * 64,
  "base_metrics": {"pass_rate": 0.70, "refusal_rate": 0.10},
  "candidate_metrics": {"pass_rate": 0.78, "refusal_rate": 0.09},
  "cases": [
    {"case_id": "case-001", "passed": True, "base_passed": True,
     "base_output": "The fixture was stale; refresh it before rerunning.",
     "candidate_output": "Refresh the stale fixture, then rerun the check.",
     "metrics": {"latency_ms": 12, "output_tokens": 9}},
    {"case_id": "case-002", "passed": True, "base_passed": False,
     "base_output": "I think there may be an issue, but it depends.",
     "candidate_output": "The migration is missing; add it.",
     "metrics": {"latency_ms": 9, "output_tokens": 7}},
    {"case_id": "case-003", "passed": False, "base_passed": False,
     "base_output": "It is a great question and both options are valid.",
     "candidate_output": "Use SQLite for this single-writer service.",
     "metrics": {"latency_ms": 8, "output_tokens": 8},
     "notes": "candidate is direct but missed the required caveat"}
  ],
  "decision": "pass",
  "recorded_at": "2026-12-04T12:00:00Z",
}
(work / "evaluation.json").write_text(json.dumps(evaluation, indent=2) + "\n")
PY

echo
echo "==> recipes"
"$bin" recipes list

echo
echo "==> dataset validation"
"$bin" datasets validate --file "$work/dataset.json"
"$bin" datasets pin --file "$work/dataset.json" --split train

echo
echo "==> generate a held-out suite from the pinned split"
"$bin" evaluation suite from-dataset --dataset "$work/dataset.json" --split heldout --id demo-heldout --grader contains --out "$work/generated-suite.json"
"$bin" evaluation suite validate --file "$work/generated-suite.json"
"$bin" evaluation suite from-dataset --dataset "$work/dataset.json" --split heldout --id demo-style --grader slop --out "$work/style-suite.json"
"$bin" evaluation suite validate --file "$work/style-suite.json"

echo
echo "==> dataset build (deterministic splits, scrubbed rows)"
"$bin" datasets build --spec "$work/dataset-spec.json"
"$bin" datasets scan --json "$work/scan.jsonl"

echo
echo "==> verify the built dataset files"
"$bin" datasets verify --file "$work/built-dataset/dataset.json"

echo
echo "==> build and explain the plan"
"$bin" plans create --input "$work/plan-input.json" --out "$work/plan.json"
"$bin" plans explain --file "$work/plan.json" --strict
"$bin" plans pin-tools --file "$work/plan.json" --out "$work/plan.pinned.json" --gpu
"$bin" engines qualify --recipe lora-sft --gpu --write-receipt "$work/toolchain.json"

echo
echo "==> durable job lifecycle"
"$bin" jobs create --plan "$work/plan.pinned.json"
"$bin" jobs admit-check --id job-demo-lora --write-disk-request "$work/disk-request.json"
"$bin" jobs transition --id job-demo-lora --to admitted --reason "demo capacity granted"
"$bin" workers register --id demo-worker --hostname demo-host --platform linux/amd64 --gpu-count 1 --label demo
"$bin" workers dispatch --job job-demo-lora --worker demo-worker
"$bin" workers assignments
"$bin" jobs run --id job-demo-lora --worker demo-worker --require-pinned-tools --verify-digests
"$bin" workers assignments
"$bin" jobs evaluate --id job-demo-lora --result "$work/evaluation.json" --promote
"$bin" jobs watch --id job-demo-lora --json
"$bin" jobs logs --id job-demo-lora --tail 5
"$bin" plans estimate-capacity --file "$work/plan.json"

echo
echo "==> promotion and rollback surface"
"$bin" variants promote --job job-demo-lora
"$bin" variants current --role code.local

echo
echo "==> text adapter catalog and target recipe"
"$bin" adapters list
"$bin" adapters check --id job-demo-lora --target ollama
"$bin" adapters materialize --id job-demo-lora --target ollama \
  --base-model demo-base --model-id model-forge/demo-lora --out "$work/adapter-recipe"

echo
echo "==> recipe qualification"
"$bin" engines qualify --recipe lora-sft --allow-unqualified --json > "$work/qualification.json"

echo
echo "==> experiment comparison and operator studio"
"$bin" experiments create --job job-demo-lora --description "demo comparison"
"$bin" studio drilldown --id exp-demo-1
"$bin" experiments compare --id exp-demo-1
"$bin" studio report --format html --out "$work/studio.html"
"$bin" variants list

echo
echo "==> model card"
"$bin" jobs report --id job-demo-lora

echo
echo "demo complete: $work/plan.json and the ledger under $data/ledger"
