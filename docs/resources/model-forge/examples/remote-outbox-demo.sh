#!/usr/bin/env bash
# End-to-end proof that a completed worker result survives a coordinator
# partition. The worker talks through a proxy that rejects the first result
# POST. The run is persisted in the worker outbox; a later flush re-uploads the
# artifact and posts the result, and collection verifies the digest.
set -euo pipefail

here="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
repo_root="$(git -C "$here" rev-parse --show-toplevel 2>/dev/null || echo "$here/../..")"
work="$(mktemp -d "${TMPDIR:-/tmp}/model-forge-outbox.XXXXXX")"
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
job="job-outbox-$(date +%s)-$$"
mkdir -p "$coord/artifacts/$job" "$worker" "$work/source"
printf 'tiny gguf bytes for outbox transfer\n' > "$work/source/base.gguf"
printf '{"license":"Apache-2.0","reviewed":"2026-12-06"}\n' > "$work/source/rights.json"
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
    "job_id": job, "experiment_id": "exp-outbox", "arm_id": "arm-outbox", "role": "code.local",
    "recipe_id": "quantize-gguf",
    "base": {"model_id": "demo/base", "source": "https://example.invalid/base", "revision": "a" * 40,
             "format": "gguf", "files": [base], "rights": rights_pin},
    "base_rights": rights_pin, "rights": rights_pin,
    "evaluation": {"suite_id": "outbox-demo", "suite_revision": "b" * 40, "case_manifest_sha256": "c" * 64,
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
"$bin" workers register --id outbox-worker --hostname demo --platform linux/amd64 --label demo --root "$coord" --json > /dev/null

token="outbox-demo-token-1234"
port=18125
echo "==> starting a proxy that rejects the first result POST"
python3 - "$port" "http://127.0.0.1:$((port+1))" <<'PY' > "$work/proxy.log" 2>&1 &
import sys, urllib.error, urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer

listen = int(sys.argv[1])
target = sys.argv[2]
fail_next = {"result": True}

class Proxy(BaseHTTPRequestHandler):
    def _proxy(self):
        length = int(self.headers.get("Content-Length", "0") or 0)
        body = self.rfile.read(length) if length else None
        if self.command == "POST" and self.path.endswith("/result") and fail_next["result"]:
            fail_next["result"] = False
            self.send_response(503)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(b'{"error":"injected partition"}')
            return
        request = urllib.request.Request(target + self.path, data=body, method=self.command)
        for key, value in self.headers.items():
            if key.lower() not in ("host", "content-length"):
                request.add_header(key, value)
        try:
            with urllib.request.urlopen(request) as response:
                payload = response.read()
                self.send_response(response.status)
                for key, value in response.headers.items():
                    if key.lower() not in ("transfer-encoding", "connection", "content-length"):
                        self.send_header(key, value)
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)
        except urllib.error.HTTPError as error:
            payload = error.read()
            self.send_response(error.code)
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)

    do_GET = do_POST = do_PUT = do_HEAD = _proxy
    def log_message(self, *args):
        pass

# The real coordinator listens on listen+1; the proxy on listen.
HTTPServer(("127.0.0.1", listen), Proxy).serve_forever()
PY
proxy_pid=$!
# The proxy listens on `port`; the real coordinator uses `port+1`.
"$bin" workers serve --addr "127.0.0.1:$((port+1))" --token "$token" --root "$coord" > "$work/coordinator.log" 2>&1 &
coordinator_pid=$!
trap 'kill "$coordinator_pid" "$proxy_pid" 2>/dev/null || true; rm -rf "$work"' EXIT
sleep 2

echo "==> scheduling the job through the real coordinator"
"$bin" workers schedule --job "$job" --coordinator "http://127.0.0.1:$((port+1))" --token "$token" \
  --require-label demo --root "$coord" --json > /dev/null

echo "==> running the job through the proxy; the result POST is rejected"
if "$bin" workers join --coordinator "http://127.0.0.1:$port" --token "$token" --id outbox-worker \
  --label demo --remote --once --root "$worker" --json > "$work/join.json" 2> "$work/join.err"; then
  echo "FAILED: worker unexpectedly delivered the result through the partition" >&2
  cat "$work/join.err" >&2
  exit 1
fi

echo "==> pending outbox entry"
"$bin" workers outbox --root "$worker" --json > "$work/outbox-before.json"
python3 - "$work/outbox-before.json" "$job" <<'PY'
import json, sys
doc = json.load(open(sys.argv[1]))
assert len(doc["outbox"]) == 1, doc
entry = doc["outbox"][0]
assert entry["job_id"] == sys.argv[2], entry
assert entry["attempts"] >= 1 and entry["last_error"], entry
print(f"pending {entry['job_id']}: state={entry['upload']['state']} attempts={entry['attempts']}")
PY

echo "==> retrying the result after the partition clears"
"$bin" workers flush-outbox --coordinator "http://127.0.0.1:$port" --token "$token" \
  --root "$worker" --json > "$work/flush.json"
python3 - "$work/flush.json" <<'PY'
import json, sys
report = json.load(open(sys.argv[1]))
assert report["flushed"] == 1 and report["pending"] == 0, report
print("flushed 1 pending result")
PY
"$bin" workers outbox --root "$worker" --json > "$work/outbox-after.json"
python3 - "$work/outbox-after.json" <<'PY'
import json, sys
doc = json.load(open(sys.argv[1]))
assert doc["outbox"] == [], doc
print("outbox empty after delivery")
PY

echo "==> collecting the verified artifact"
"$bin" workers collect --job "$job" --coordinator "http://127.0.0.1:$port" --token "$token" \
  --root "$coord" --out "$coord/collected/$job" --json > /dev/null
expected="$(sha256sum "$work/source/base.gguf" | awk '{print $1}')"
actual="$(sha256sum "$coord/collected/$job/model.gguf" | awk '{print $1}')"
if [ "$expected" != "$actual" ]; then
  echo "FAILED: collected artifact digest $actual does not match input $expected" >&2
  exit 1
fi

echo
echo "outbox demo complete: pending result survived the partition and was delivered on retry"
echo "artifact sha256 $actual"
