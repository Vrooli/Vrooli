"""Build once and run each registered browser check in a fresh home."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from time import monotonic

from check_requirements import REGISTRY, ROOT, read


def browser_cases():
    cases = {}
    for module in read(REGISTRY / "index.json")["imports"]:
        for row in read(REGISTRY / module)["requirements"]:
            for entry in row["validation"]:
                ref = Path(entry["ref"])
                if (entry["type"] == "test" and entry["status"] == "implemented"
                        and ref.parent == Path("scripts/browser") and ref.suffix == ".py"):
                    cases.setdefault(ref.name, set()).add(row["id"])
    return {script: sorted(ids) for script, ids in sorted(cases.items())}


def case_env(parent, bundle, script):
    env = dict(parent)
    for name in ("IMAGE_TOOLS_SCALE", "IMAGE_TOOLS_TRYOUT_ROOT", "IMAGE_TOOLS_TEST_LICENSES",
                 "IMAGE_TOOLS_STUDIO_PROOF", "IMAGE_TOOLS_TEST_SHOTS"):
        env.pop(name, None)
    env.update(IMAGE_TOOLS_TEST_BUNDLE=str(bundle), IMAGE_TOOLS_MODEL_AUTO_ACQUIRE="false",
               IMAGE_TOOLS_TEST_SCRIPT=str(ROOT / "scripts/browser" / script))
    if script == "scale.py":
        env["IMAGE_TOOLS_SCALE"] = "1"
    return env


def execute(cases):
    results = {}
    with TemporaryDirectory(prefix="tarazed-browser-") as root:
        bundle = Path(root).resolve() / "dist"
        subprocess.run(["pnpm", "exec", "vite", "build", "--outDir", str(bundle)],
                       cwd=ROOT / "ui", stdout=sys.stderr, check=True)
        for script, ids in cases.items():
            start = monotonic()
            print(f"Checking {script} for {', '.join(ids)}", file=sys.stderr, flush=True)
            proc = subprocess.run(["make", "browser-test"], cwd=ROOT, stdout=sys.stderr,
                                  env=case_env(os.environ, bundle, script))
            results[script] = {"requirements": ids, "passed": proc.returncode == 0,
                               "seconds": round(monotonic() - start, 2)}
    print(json.dumps(results, indent=2))
    return int(not all(row["passed"] for row in results.values()))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--list", action="store_true", help="print the plan without building")
    parser.add_argument("requirements", nargs="*", help="only these requirement IDs")
    args = parser.parse_args()
    cases = browser_cases()
    requested = set(args.requirements)
    missing = requested.difference(*cases.values())
    if missing:
        parser.error("No registered browser check for " + ", ".join(sorted(missing)))
    if requested:
        cases = {name: ids for name, ids in cases.items() if requested.intersection(ids)}
    if not cases:
        parser.error("No browser checks registered")
    if args.list:
        print(json.dumps(cases, indent=2))
        return 0
    return execute(cases)


if __name__ == "__main__":
    sys.exit(main())
