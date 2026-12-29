"""Freeze a trusted local Model Forge checkpoint decision into a replayable zipapp."""
import argparse
import ast
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

# Only JSON is supplied by the experiment. Evaluator code comes from this tool tree.
_ENTRY = '''import sys, json, tempfile
from pathlib import Path
from zipfile import ZipFile
import audio_checkpoint

with ZipFile(sys.argv[0]) as archive, tempfile.TemporaryDirectory() as folder:
    config = json.loads(archive.read("config.json"))
    root = Path(folder)
    args = ["audio_checkpoint", str(root / "contract.json")]
    if config["baseline"]:
        args.append("--baseline")
    (root / "contract.json").write_bytes(archive.read("contract.json"))
    for i in range(config["count"]):
        run = root / str(i)
        run.mkdir()
        for name in ("records.json", "replay.json"):
            (run / name).write_bytes(archive.read(str(i) + "/" + name))
        args.append(str(run))
    sys.argv = args
    raise SystemExit(audio_checkpoint.main())
'''


def _sources():
    root = Path(__file__).resolve().parent
    pending = ["audio_checkpoint"]
    found = {}
    while pending:
        name = pending.pop()
        if name in found:
            continue
        source = (root / (name + ".py")).read_bytes()
        found[name] = source
        for node in ast.walk(ast.parse(source)):
            if isinstance(node, ast.ImportFrom):
                imports = [node.module or ""]
            elif isinstance(node, ast.Import):
                imports = [item.name for item in node.names]
            else:
                continue
            pending.extend(item for item in imports if item.startswith("audio_"))
    return {name + ".py": data for name, data in found.items()}


def freeze(output, decision, contract, runs, *, baseline=False):
    """Publish only if the archived CLI reproduces the expected bytes and exit code."""
    expected = decision.read_bytes()
    status = 0 if json.loads(expected)["selected"] else 3
    files = _sources()
    files["__main__.py"] = _ENTRY.encode()
    files["decision.json"] = expected
    files["contract.json"] = contract.read_bytes()
    files["config.json"] = json.dumps(dict(baseline=baseline, count=len(runs))).encode()
    for i, run in enumerate(runs):
        for name in ("records.json", "replay.json"):
            files[f"{i}/{name}"] = (run / name).read_bytes()
    with tempfile.TemporaryDirectory(dir=output.parent) as folder:
        path = Path(folder).resolve() / "checkpoint.pyz"
        with ZipFile(path, "x") as archive:
            for name, data in sorted(files.items()):
                item = ZipInfo(name)
                item.external_attr = 0o600 << 16
                archive.writestr(item, data, compress_type=ZIP_DEFLATED)
        path.chmod(0o600)
        result = subprocess.run([sys.executable, "-I", "-S", str(path)], cwd=folder,
                                stdout=subprocess.PIPE)
        if result.returncode != status or result.stdout != expected:
            raise ValueError("isolated checkpoint replay differs from recorded decision")
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        output.hardlink_to(path)
    return digest


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline", action="store_true")
    parser.add_argument("output", type=Path)
    parser.add_argument("decision", type=Path)
    parser.add_argument("contract", type=Path)
    parser.add_argument("runs", type=Path, nargs="+")
    args = parser.parse_args()
    print(freeze(**vars(args)), " *", args.output, sep="")
