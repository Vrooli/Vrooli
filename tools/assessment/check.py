"""Check the assessment model: have Lean prove every theorem, audit its axioms, and print the conformance vectors.

    python3 tools/assessment/check.py            # prove, audit, and compare vectors.json with what Lean prints
    python3 tools/assessment/check.py --write    # rewrite vectors.json from the model

`Assessment.lean` is the model. `Vectors.lean` evaluates it on the cases in that file and prints one JSON document; the
Python engine (`assessment.py`, replayed by `test_assessment.py`) matches that document, so a rule changed in one place
without the other fails a test. Lean runs only through `tools/lean-runner`.
"""
from __future__ import annotations

import argparse
import importlib.util
import json
import os
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
MODEL = HERE / "Assessment.lean"
CASES = HERE / "Vectors.lean"
VECTORS = HERE / "vectors.json"
MARK = "VECTORS "


def _runner():
    path = HERE.parent / "lean-runner" / "lean_runner.py"
    spec = importlib.util.spec_from_file_location("lean_runner", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def theorems(source: str) -> list[str]:
    """Every theorem the model states, in order."""
    return re.findall(r"^theorem\s+([A-Za-z_][A-Za-z0-9_']*)", source, flags=re.M)


def run() -> dict:
    """Prove the model and return {lean, theorems, axiom_audit, model_sha256, vectors}."""
    runner = _runner()
    names = theorems(MODEL.read_text())
    audit_file = "import Assessment\n" + "\n".join(f"#print axioms Assessment.{name}" for name in names) + "\n"
    result = runner.run(audit_file.encode(), len(names), refused="Lean refused the assessment model", timeout=300,
                        retries=1, imports=[MODEL])
    version, audit = result
    return {"lean": version, "theorems": names, "axiom_audit": audit, "model_sha256": result.imports[MODEL.name],
            "vectors": vectors(runner)}


def vectors(runner) -> dict:
    """The JSON document `Vectors.lean` prints, read from Lean's own output."""
    import subprocess
    import tempfile

    lean = runner.toolchain()
    with tempfile.TemporaryDirectory(prefix="assessment-model-") as tmp:
        env = {**os.environ, "LEAN_PATH": tmp}
        (Path(tmp) / MODEL.name).write_bytes(MODEL.read_bytes())
        subprocess.run([lean, "-o", MODEL.with_suffix(".olean").name, MODEL.name], cwd=tmp, env=env, check=True,
                       capture_output=True, text=True, timeout=300)
        (Path(tmp) / CASES.name).write_bytes(CASES.read_bytes())
        out = subprocess.run([lean, CASES.name], cwd=tmp, env=env, check=True, capture_output=True, text=True,
                             timeout=300).stdout
    lines = [line[len(MARK):] for line in out.splitlines() if line.startswith(MARK)]
    if len(lines) != 1:
        raise SystemExit(f"Vectors.lean printed {len(lines)} vector documents, expected 1")
    return json.loads(lines[0])


def render(document: dict) -> str:
    """One case per line, so a changed rule shows as changed rows."""
    def rows(key):
        return ",\n".join("  " + json.dumps(row, sort_keys=True, separators=(",", ":")) for row in document[key])
    return ("{\n \"cases\": [\n" + rows("cases") + "\n ],\n"
            " \"reserve\": [\n" + rows("reserve") + "\n ],\n"
            " \"seeded\": [\n" + rows("seeded") + "\n ],\n"
            " \"review\": [\n" + rows("review") + "\n ],\n"
            " \"flags\": [\n" + rows("flags") + "\n ],\n"
            " \"dispositions\": [\n" + rows("dispositions") + "\n ]\n}\n")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--write", action="store_true", help="rewrite vectors.json from the model")
    args = parser.parse_args(argv)
    report = run()
    text = render(report["vectors"])
    if args.write:
        VECTORS.write_text(text)
    elif not VECTORS.is_file() or VECTORS.read_text() != text:
        print("vectors.json differs from what the model prints; run with --write and re-run the tests", file=sys.stderr)
        return 1
    print(f"assessment model: {len(report['theorems'])} theorems proved, axioms audited; "
          f"{len(report['vectors']['cases'])} vectors; model {report['model_sha256'][:12]}; {report['lean'].split(',')[0]})")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
