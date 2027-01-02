#!/usr/bin/env python3
"""Exercise a new tool, including the two ways an undeclared runner could leak.

All edits occur in a temporary sibling so the Go modules retain their relative
package dependencies. The only service is a local test router with memory blobs.
"""

import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

source = Path(__file__).resolve().parents[1]


def exercise(root):
    for path in ("api/internal", "api/handlers", "api/cmd/gen-capability",
                 "cli/internal", "cli/domains"):
        shutil.copytree(source / path, root / path)
    for name in ("api/go.mod", "api/go.sum", "cli/go.mod", "cli/go.sum", "cli/commands.json"):
        shutil.copy(source / name, root / name)
    for path in (source / "cli").glob("*.go"):
        shutil.copy(path, root / "cli")
    for path in ("docs/reference", "ui/src/api"):
        (root / path).mkdir(parents=True)
    environment = dict(os.environ, GOWORK="off", VROOLI_HOME=str(root / "private"),
                       TOOL_CLI=str(root / "tool-cli"))

    def go(module, *args, failure=None):
        process = subprocess.run(["go", *args], cwd=root / module, env=environment,
                                 stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        if failure is None and process.returncode == 0:
            return process.stdout
        if failure and process.returncode and failure in process.stdout:
            return process.stdout
        raise RuntimeError(f"go {' '.join(args)}\n{process.stdout}")

    runner = root / "api/internal/ops/ops.go"
    original = runner.read_text()
    point = "frameOp(opid.Adjust, Adjust),"
    if point not in original:
        raise ValueError("choose an existing pixel operation as the insertion point")
    runner.write_text(original.replace(point, point + '\nframeOp("test_lift", Adjust),'))
    go("api", "test", "./internal/capability", "-run", "TestManifestsAreTheOperationSet",
       failure='operation "test_lift" has no capability manifest')
    print("Caught an executable tool absent from the list", flush=True)

    path = root / "api/internal/capability/manifests.seed.json"
    registry = json.loads(path.read_text())
    base = next(m for m in registry["manifests"] if m["id"] == "adjust")
    lift = dict(base, id="test_lift", name="Test lift",
                settings=[dict(base["settings"][0], id="lift", name="Lift")])
    for key in ("cli", "ideas", "preview"):
        lift.pop(key, None)
    registry["manifests"].append(lift)
    path.write_text(json.dumps(registry, indent=2) + "\n")
    runner.write_text(original.replace(point, point + '\nframeOp(opid.TestLift, testLift),') + """
func testLift(im image.Image, options *Settings) (image.Image, error) {
    return Adjust(im, &Settings{Brightness: options.Lift})
}
""")
    contract = json.loads((source.parents[1] / ".vrooli/repo-contract.json").read_text())
    manifest = contract["scenario"]["well_known_paths"]["cli_manifest"]
    if not (root / manifest).resolve().is_relative_to(root.resolve()):
        raise ValueError("CLI manifest must stay inside the temporary scenario")
    go("api", "run", "./cmd/gen-capability", "-manifest", str(root / manifest))
    for name in ("ui/src/api/tools.generated.ts", "docs/reference/tools.md", manifest):
        if "test_lift" not in (root / name).read_text():
            raise RuntimeError(f"new tool missing from {name}")

    outside = root / "cli/unbound.go"
    outside.write_text('package main\nconst invented = "test_lift"\n')
    go("api", "test", "./internal/capability", "-run", "TestOperationIDsAreBound",
       failure="unbound.go:2:")
    outside.unlink()
    print("Caught an operation literal in an unrelated package", flush=True)

    checker = ["node", source / "ui/scripts/check-tool-ids.mjs", root]
    subprocess.run(checker, check=True, env=environment)
    consumer = root / "ui/src/unbound.ts"
    consumer.write_text('export const outside = "test_lift";\n')
    check = subprocess.run(checker, env=environment, text=True, capture_output=True)
    if check.returncode != 1 or "unbound.ts:1 use toolById.test_lift.id" not in check.stderr:
        raise RuntimeError(f"missed a literal in a UI consumer: {check.stderr}")
    consumer.unlink()
    print("Caught an operation literal in a UI consumer", flush=True)

    shutil.copy(source / "core/new-tool.go.txt", root / "api/handlers/ops/new_tool_test.go")
    go("cli", "build", "-o", environment["TOOL_CLI"], ".")
    go("api", "test", "./internal/capability", "./handlers/ops", "-count=1", "-run",
       "Test(NewTool|OperationIDsAreBound|GeneratedContracts|EveryPixelRunnerIsDeclared)")
    print("Test lift ran through the generated CLI and typed RPC, and appears in discovery, cards and docs")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(dir=source.parent, prefix=".check-tool-") as work:
        exercise(Path(work))
