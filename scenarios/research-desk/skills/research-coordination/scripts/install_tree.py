#!/usr/bin/env python3
"""Install a staged research-coordination tree over the live one without stopping anything that reads it.

Usage: install_tree.py STAGED --plan INSTALL.json --review SHADOW.json --before DIR [--target TREE] [--home H] [--dry-run] [--json]

INSTALL.json: {"files": ["scripts/x.py", ...], "remove": ["scripts/old.py", ...]}. `files` are paths under STAGED in the
order they replace the live ones (a callee before its caller; a Lean module before the root that imports it); `remove`
is optional. The steps, each a whole-file rename so a reader sees the old file or the new one, never half:
  1. refuse (nothing touched) unless SHADOW.json, from `model.py certify --shadow STAGED --keep DIR`, reviews this very
     tree after its last change and blocks no topic; refuse a plan with a path outside the tree or missing from STAGED.
     The installed checker is never edited in place: a change reaches it only through this review and this script;
  2. mark the tree `.install-in-progress`: certificates written while it stands are `unverified`, not refused;
  3. back up every file that will be replaced or removed to DIR/<path> with its sha256 in DIR/SHA256SUMS;
  4. copy the files that are new first (nothing reads them yet), then replace the others in the plan's order;
  5. delete the `remove` files; drop the marker; run `model.py certify --stale` so the sweep list is printed.
A failure after step 2 puts every touched file back from DIR. Exit 0 installed, 1 failed and restored, 2 plan refused,
3 installed but `certify --stale` did not run.
"""

import argparse
import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

MARKER = ".install-in-progress"
HERE = Path(__file__).resolve().parent


def sha(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def put(source: Path, dest: Path) -> None:
    """Copy `source` to `dest` as one rename."""
    dest.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=dest.parent, prefix=f".{dest.name}.", delete=False) as fh:
        temp = Path(fh.name)
        fh.write(source.read_bytes())
    shutil.copymode(source, temp)
    os.replace(temp, dest)


def check_review(review: Path, staged: Path) -> None:
    """The upgrade review of `staged` is current and clean, or ValueError."""
    data = json.loads(review.read_text(encoding="utf-8"))
    if Path(data["candidate"]).resolve() != staged:
        raise ValueError(f"{review} reviews {data['candidate']}, not {staged}")
    if data["blocking"]:
        raise ValueError(f"the review blocks the install: the candidate cannot certify {', '.join(data['blocking'][:6])}"
                         + (" ..." if len(data["blocking"]) > 6 else ""))
    newest = max((p.stat().st_mtime for part in ("scripts", "verification", "references") for p in (staged / part).rglob("*")
                  if p.is_file() and "__pycache__" not in p.parts), default=0)
    if review.stat().st_mtime < newest:
        raise ValueError("the staged tree changed after the review; run certify --shadow again")


def plan_of(staged: Path, target: Path, plan: dict) -> dict:
    files, remove = plan.get("files", []), plan.get("remove", [])
    if not isinstance(files, list) or not isinstance(remove, list) or not all(isinstance(p, str) for p in files + remove):
        raise ValueError("the plan is {\"files\": [paths], \"remove\": [paths]}")
    for rel in files + remove:
        if Path(rel).is_absolute() or ".." in Path(rel).parts or not rel:
            raise ValueError(f"{rel!r} is not a path inside the tree")
    if dup := sorted({p for p in files if files.count(p) > 1}):
        raise ValueError(f"listed twice: {', '.join(dup)}")
    if missing := [p for p in files if not (staged / p).is_file()]:
        raise ValueError(f"not in the staged tree: {', '.join(missing)}")
    if gone := [p for p in remove if not (target / p).is_file()]:
        raise ValueError(f"cannot remove, not in the live tree: {', '.join(gone)}")
    changed = [p for p in files if not (target / p).is_file() or sha(staged / p) != sha(target / p)]
    return {"add": [p for p in changed if not (target / p).is_file()],
            "replace": [p for p in changed if (target / p).is_file()], "remove": remove,
            "unchanged": [p for p in files if p not in changed]}


def install(staged: Path, target: Path, before: Path, steps: dict) -> list[dict]:
    done, backed = [], []
    marker = target / MARKER
    marker.write_text(json.dumps({"started_by": os.getpid()}), encoding="utf-8")
    try:
        sums = []
        for rel in steps["replace"] + steps["remove"]:
            (before / rel).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(target / rel, before / rel)
            sums.append(f"{sha(before / rel)}  {before / rel}")
            backed.append(rel)
        with (before / "SHA256SUMS").open("a", encoding="utf-8") as fh:
            fh.write("".join(line + "\n" for line in sums))
        for verb, paths in (("add", steps["add"]), ("replace", steps["replace"])):
            for rel in paths:
                put(staged / rel, target / rel)
                done.append({"do": verb, "path": rel, "sha256": sha(target / rel)})
        for rel in steps["remove"]:
            (target / rel).unlink()
            done.append({"do": "remove", "path": rel})
    except BaseException:
        for step in reversed(done):
            if step["do"] == "add":
                (target / step["path"]).unlink(missing_ok=True)
        for rel in backed:
            put(before / rel, target / rel)
        raise
    finally:
        marker.unlink(missing_ok=True)
    return done


def sweep(target: Path, home: str | None) -> tuple[int, str]:
    cmd = [sys.executable, "-I", "-B", str(target / "scripts" / "model.py"), "certify", "--stale", *(["--home", home] if home else [])]
    try:
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=600)
    except (OSError, subprocess.SubprocessError) as exc:
        return 1, str(exc)
    return proc.returncode, (proc.stdout if proc.returncode == 0 else proc.stdout + proc.stderr).strip()


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("staged", type=Path)
    ap.add_argument("--plan", type=Path, required=True)
    ap.add_argument("--review", type=Path, required=True, help="SHADOW.json from certify --shadow STAGED --keep DIR")
    ap.add_argument("--before", type=Path, required=True, help="where the replaced files are backed up")
    ap.add_argument("--target", type=Path, default=HERE.parent, help="the live tree (default: the one this script is in)")
    ap.add_argument("--home", help="research home for the final certify --stale")
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--json", action="store_true")
    a = ap.parse_args(argv)
    staged, target = a.staged.resolve(), a.target.resolve()
    try:
        check_review(a.review, staged)
        steps = plan_of(staged, target, json.loads(a.plan.read_text(encoding="utf-8")))
    except (OSError, ValueError, KeyError) as exc:
        print(f"refused: {exc}", file=sys.stderr)
        return 2
    try:
        if time.time() - (target / MARKER).stat().st_mtime < 900:
            print(f"refused: another install is in progress ({target / MARKER})", file=sys.stderr)
            return 2
    except OSError:
        pass
    result = {"target": str(target), "before": str(a.before), "plan": steps, "dry_run": a.dry_run}
    if not a.dry_run:
        try:
            result["done"] = install(staged, target, a.before, steps)
        except BaseException as exc:
            print(f"install failed and was restored from {a.before}: {exc!r}", file=sys.stderr)
            return 1
        code, result["stale"] = sweep(target, a.home)
        result["sweep_exit"] = code
    print(json.dumps(result, indent=2) if a.json else "\n".join(
        [f"{'would ' if a.dry_run else ''}add {len(steps['add'])}, replace {len(steps['replace'])}, remove {len(steps['remove'])}, "
         f"{len(steps['unchanged'])} already identical"] + ([result["stale"]] if result.get("stale") else [])))
    return 0 if a.dry_run or result["sweep_exit"] == 0 else 3


if __name__ == "__main__":
    sys.exit(main())
