#!/usr/bin/env bash
# End-to-end demonstration of cross-host runtime transport. The coordinator
# publishes a digest-pinned runtime archive; a worker with its own data root
# fetches it, verifies the digest, extracts a relocatable tree, probes the
# interpreter, and advertises the runtime digest for scheduling.
#
# The archive contains a tiny shell "python" so the demo needs no multi-GB
# wheelhouse. The transport, digest checks, extraction, probe, and scheduler
# label are the real mechanisms a training runtime uses.
set -euo pipefail

here="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
repo_root="$(git -C "$here" rev-parse --show-toplevel 2>/dev/null || echo "$here/../..")"
work="$(mktemp -d "${TMPDIR:-/tmp}/model-forge-runtime.XXXXXX")"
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
tree="$work/tree"
mkdir -p "$coord" "$worker" "$tree/bin"

cat > "$tree/bin/python3" <<'SH'
#!/bin/sh
if [ "$1" = "-c" ]; then
  case "$2" in
    *importlib.metadata*) echo '{"torch":"2.4.1","peft":"0.12.0"}' ;;
    *sys.version*) echo 3.11.8 ;;
    *) echo "runtime ok" ;;
  esac
  exit 0
fi
echo "Python 3.11.8"
SH
chmod +x "$tree/bin/python3"
printf 'runtime demo\n' > "$tree/READY"

echo "==> packaging a relocatable runtime tree"
tar -C "$tree" -czf "$work/runtime.tar.gz" .

echo "==> publishing the runtime bundle and archive by digest"
"$bin" workers publish-runtime \
  --python "$tree/bin/python3" \
  --archive "$work/runtime.tar.gz" \
  --package torch=2.4.1 \
  --engine peft=0.12.0 \
  --env HF_HUB_OFFLINE=1 \
  --out "$work/runtime-bundle.json" \
  --root "$coord" --json > "$work/published.json"

digest="$(python3 - "$work/runtime-bundle.json" <<'PY'
import json, sys
print(json.load(open(sys.argv[1]))["sha256"])
PY
)"
test -n "$digest" || { echo "FAILED: runtime bundle has no digest" >&2; exit 1; }
echo "runtime digest: $digest"
"$bin" workers runtimes --root "$coord" --json > "$work/runtimes.json"
python3 - "$work/runtimes.json" "$digest" <<'PY'
import json, sys
doc = json.load(open(sys.argv[1]))
assert any(item["sha256"] == sys.argv[2] for item in doc["runtimes"]), doc
print("managed catalog entries:", len(doc["runtimes"]))
PY

token="runtime-demo-token-1234"
port=18124
echo "==> starting the coordinator on 127.0.0.1:$port"
"$bin" workers serve --addr "127.0.0.1:$port" --token "$token" --root "$coord" > "$work/coordinator.log" 2>&1 &
coordinator_pid=$!
trap 'kill "$coordinator_pid" 2>/dev/null || true; rm -rf "$work"' EXIT
sleep 2

echo "==> worker fetches and verifies the runtime from the coordinator blob store"
"$bin" workers verify-runtime \
  --bundle "$work/runtime-bundle.json" \
  --coordinator "http://127.0.0.1:$port" --token "$token" \
  --root "$worker" --runtime-root "$worker/runtime" \
  --json > "$work/runtime-receipt.json"

python3 - "$work/runtime-receipt.json" "$digest" "$worker" <<'PY'
import json, pathlib, sys
receipt = json.load(open(sys.argv[1]))
digest, worker = sys.argv[2], pathlib.Path(sys.argv[3])
assert receipt["source_sha256"] == digest, receipt
assert receipt["probed_python"] == "3.11.8", receipt
assert receipt["interpreter"] == str(worker / "runtime/bin/python3"), receipt
assert receipt["environment"]["HF_HUB_OFFLINE"] == "1", receipt
assert receipt["environment"]["MODEL_FORGE_RUNTIME_ROOT"] == str(worker / "runtime"), receipt
print(f"probed python: {receipt['probed_python']}")
print(f"interpreter:   {receipt['interpreter']}")
print(f"engines:       {', '.join(receipt['engines'])}")
PY

# The source archive is no longer needed: everything must come from the
# worker's own extracted tree.
rm -rf "$tree" "$work/runtime.tar.gz"

echo "==> running the extracted interpreter under the receipt environment"
runtime_env="$worker/runtime"
out="$(env -i PATH="$runtime_env/bin:/usr/bin:/bin" VIRTUAL_ENV="$runtime_env" \
  MODEL_FORGE_RUNTIME_ROOT="$runtime_env" HF_HUB_OFFLINE=1 \
  "$runtime_env/bin/python3" -c 'print("runtime ok")')"
test "$out" = "runtime ok" || { echo "FAILED: extracted runtime did not run: $out" >&2; exit 1; }

echo "==> advertising the runtime digest for scheduling"
"$bin" workers register --id runtime-worker --hostname demo --platform linux/amd64 \
  --gpu-count 0 --runtime "$digest" --root "$worker" --json > "$work/worker.json"
python3 - "$work/worker.json" "$digest" <<'PY'
import json, sys
worker = json.load(open(sys.argv[1]))
assert worker["runtime"] == sys.argv[2], worker
assert any(label == "runtime:" + sys.argv[2] for label in worker.get("labels", [])), worker
print(f"worker {worker['id']} advertises runtime {worker['runtime'][:12]}")
PY

echo
echo "remote runtime demo complete: coordinator $coord, worker $worker"
echo "runtime sha256 $digest"
