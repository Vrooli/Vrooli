#!/usr/bin/env bash
# End-to-end demonstration of distributed worker transport with separate data
# roots. It proves plan/input transfer by digest, worker-local materialization,
# artifact upload, and verified collection without a shared filesystem.
#
# Uses the same fake quantizer pattern as the main walkthrough: the transport is
# real, the engine is a deterministic copy so the demo needs no GPU or model.
set -euo pipefail

here="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
repo_root="$(git -C "$here" rev-parse --show-toplevel 2>/dev/null || echo "$here/../..")"
work="$(mktemp -d "${TMPDIR:-/tmp}/model-forge-remote.XXXXXX")"
if [ "${MODEL_FORGE_DEMO_KEEP:-}" = "1" ]; then
  echo "keeping demo directory: $work"
else
  trap 'rm -rf "$work"' EXIT
fi

bin="$work/resource-model-forge"
echo "==> building model-forge CLI"
(cd "$repo_root/resources" && GOWORK=off go build -o "$bin" ./model-forge/cli)

coord="$work/coord"
worker="$work/worker"
job="job-remote-$(date +%s)-$$"
mkdir -p "$coord/artifacts/$job" "$worker" "$work/source"
printf 'tiny gguf bytes for remote transfer\n' > "$work/source/base.gguf"
printf '{"license":"Apache-2.0","reviewed":"2026-12-05"}\n' > "$work/source/rights.json"
cat > "$work/source/fake-quantize" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
cp "$1" "$2"
SH
chmod +x "$work/source/fake-quantize"

python3 - "$work" "$job" <<'PY'
import hashlib, json, pathlib, sys
work = pathlib.Path(sys.argv[1])
job = sys.argv[2]
def pin(path):
    body = path.read_bytes()
    return {"path": str(path), "sha256": hashlib.sha256(body).hexdigest(), "bytes": len(body)}
base = pin(work / "source/base.gguf")
rights = pin(work / "source/rights.json")
tool = pin(work / "source/fake-quantize")
rights_pin = {
    "ref": str(work / "source/rights.json"), "sha256": rights["sha256"], "license": "Apache-2.0",
    "classification": "unrestricted", "evidence_url": "https://example.invalid/license",
    "uses": ["local_inference"],
}
plan = {
    "job_id": job, "experiment_id": "exp-remote", "arm_id": "arm-remote", "role": "code.local",
    "recipe_id": "quantize-gguf",
    "base": {"model_id": "demo/base", "source": "https://example.invalid/base", "revision": "a" * 40,
             "format": "gguf", "files": [base], "rights": rights_pin},
    "base_rights": rights_pin, "rights": rights_pin,
    "evaluation": {"suite_id": "remote-demo", "suite_revision": "b" * 40, "case_manifest_sha256": "c" * 64,
                   "split": "heldout", "grader_revision": "d" * 40, "primary_metric": "pass_rate",
                   "min_delta": 0.0, "tolerance": 0.1, "require_fidelity": True,
                   "guardrail_cases": {"pass_rate": 1}},
    "output": {"path": str(work / "coord/artifacts" / job / "model.gguf"), "format": "gguf", "kind": "gguf"},
    "capacity": {"ram_peak_bytes": 268435456, "vram_peak_bytes": 0, "gpu_required": False,
                 "disk_paths": [{"path": str(work / "coord/artifacts" / job),
                                 "role": "candidate-output", "peak_bytes": 67108864}]},
    "tool_pins": [{"name": "llama-quantize", "version": "demo", "executable": str(work / "source/fake-quantize"),
                   "sha256": tool["sha256"], "bytes": tool["bytes"]}],
    "seed": 42,
}
(work / "plan-input.json").write_text(json.dumps(plan, indent=2) + "\n")
PY

echo "==> creating the coordinator job"
"$bin" plans create --input "$work/plan-input.json" --out "$work/plan.json" --json > /dev/null
"$bin" jobs create --plan "$work/plan.json" --root "$coord"
"$bin" workers publish-tools --job "$job" --root "$coord" --json > /dev/null
"$bin" workers register --id demo-worker --hostname demo --platform linux/amd64 --label demo --root "$coord" --json > /dev/null

token="remote-demo-token-1234"
echo "==> starting the coordinator"
"$bin" workers serve --addr 127.0.0.1:18098 --token "$token" --root "$coord" > "$work/coordinator.log" 2>&1 &
coordinator_pid=$!
trap 'kill "$coordinator_pid" 2>/dev/null || true; rm -rf "$work"' EXIT
sleep 2

"$bin" workers schedule --job "$job" --coordinator http://127.0.0.1:18098 --token "$token" \
  --require-label demo --root "$coord" --json > /dev/null

echo "==> running the plan on a worker with its own data root and no toolchain"
# The coordinator published the pinned tool by digest. Remove the source and
# unset the env var so the worker must provision it from the blob store.
rm -f "$work/source/fake-quantize"
unset MODEL_FORGE_LLAMA_QUANTIZE
"$bin" workers join --coordinator http://127.0.0.1:18098 --token "$token" --id demo-worker \
  --label demo --remote --once --root "$worker" --json > /dev/null
tool="$worker/work/remote/$job/tools/llama-quantize"
test -x "$tool" || { echo "FAILED: worker did not provision the pinned tool at $tool" >&2; exit 1; }

echo "==> collecting the verified artifact into the coordinator root"
"$bin" workers collect --job "$job" --coordinator http://127.0.0.1:18098 --token "$token" \
  --root "$coord" --out "$coord/collected/$job" --json > /dev/null

expected="$(sha256sum "$work/source/base.gguf" | awk '{print $1}')"
actual="$(sha256sum "$coord/collected/$job/model.gguf" | awk '{print $1}')"
if [ "$expected" != "$actual" ]; then
  echo "FAILED: collected artifact digest $actual does not match input $expected" >&2
  exit 1
fi

echo "==> worker materialization"
python3 - "$worker" "$job" <<'PY'
import json, pathlib, sys
worker = pathlib.Path(sys.argv[1])
job = sys.argv[2]
receipt = json.loads((worker / "work/remote" / job / "materialization.json").read_text())
print(f"source plan: {receipt['source_plan_sha256'][:12]}")
print(f"local plan:  {receipt['local_plan_sha256'][:12]}")
for entry in receipt["files"]:
    print(f"  {entry['role']}: {entry['local_path']}")
for entry in receipt.get("tools", []):
    print(f"  tool {entry['name']}: {entry['source']} -> {entry['executable']}")
PY

echo "==> result manifest"
"$bin" workers result --job "$job" --coordinator http://127.0.0.1:18098 --token "$token" --root "$coord"

echo
echo "remote worker demo complete: coordinator $coord, worker $worker"
echo "artifact sha256 $actual"
