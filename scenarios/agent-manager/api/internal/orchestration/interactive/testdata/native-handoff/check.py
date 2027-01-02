"""Exercise the production handoff against a disposable Codex app-server."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile

fixture = Path(__file__).resolve().parent
root = next(p for p in fixture.parents if (p / "scenarios/web-console/api/go.mod").is_file())
api = root / "scenarios/agent-manager/api"
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--codex", type=Path, default=Path.home() / ".local/bin/codex")
parser.add_argument("--count", type=int, default=4)
args = parser.parse_args()
if not args.codex.is_file() or args.count < 1:
    parser.error("provide an installed Codex executable and a positive count")

with tempfile.TemporaryDirectory() as tmp:
    scratch = Path(tmp)
    # Keep this cross-module transport test out of each service's dependency graph.
    work = scratch / "go.work"
    modules = [api, root / "scenarios/web-console/api"]
    manifest = json.loads(subprocess.check_output(["go", "mod", "edit", "-json"], cwd=root))
    lines = ["go " + manifest["Go"]]
    for module in modules:
        lines.append("use " + json.dumps(str(module)))
    for entry in manifest["Replace"]:
        local = entry["New"]["Path"]
        if local.startswith("."):
            lines.append("replace " + entry["Old"]["Path"] + " => " + json.dumps(str(root / local)))
    work.write_text("\n".join(lines) + "\n")
    overlay = scratch / "overlay.json"
    source = fixture / "handoff_test.go"
    overlay.write_text(json.dumps({"Replace": {str(fixture.parent.parent / "native_live_handoff_test.go"): str(source)}}))
    binary = scratch / "handoff.test"
    subprocess.run(["go", "test", "-c", "-o", binary, "-overlay", overlay,
                    "./internal/orchestration/interactive"], cwd=api, check=True,
                   env={**os.environ, "GOWORK": str(work)})
    # No inherited credentials, user settings, live broker session or model endpoint.
    subprocess.run([binary, "-test.run=^TestRealHandoff$", "-test.v", f"-test.count={args.count}"],
                   cwd=scratch, check=True, env={"PATH": os.environ["PATH"], "HOME": tmp,
                   "HANDOFF_CODEX": str(args.codex.absolute())})
