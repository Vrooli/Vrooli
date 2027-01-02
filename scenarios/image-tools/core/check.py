#!/usr/bin/env python3
"""Prove the step rules and the permission rules, replay them in the plain versions, and check that planted faults are caught.
   check.py            everything
   check.py --write    first rewrite vectors.json after a step rule changed"""
import json, pathlib, shutil, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor
import lean
here = pathlib.Path(__file__).resolve().parent; node = lambda *a: subprocess.run(["node", *map(str, a)], capture_output=True, text=True)
rules_file = here.parent / "api/internal/safety/rules.json"
manifest_file = here.parent / "api/internal/capability/manifests.seed.json"
def steps():
    n, by = lean.prove("Steps"); new = lean.printed("Steps", here / "Vectors.lean"); file = here / "vectors.json"
    if "--write" in sys.argv: file.write_text(json.dumps(new, indent=1) + "\n")
    if json.loads(file.read_text()) != new: return "vectors.json is not what the rules say. Run check.py --write", 1
    r = node(here / "replay.mjs"); return f"steps: {n} rules proved. {r.stdout.strip()}{r.stderr}", r.returncode
def rules():
    """The rows go to Lean as numbers, and Lean's answer to 1500 random situations must be the plain version's."""
    n, by = lean.prove("Rules"); d = json.loads(rules_file.read_text()); K = list(d["facts"]); lv = ["allow", "ask", "refuse"].index
    with tempfile.TemporaryDirectory() as tmp:
        r = node(here / "rules-check.mjs", here, "--cases", f"{tmp}/c.json")
        if r.returncode: return "rules: " + r.stderr, 1
        C = json.loads(pathlib.Path(f"{tmp}/c.json").read_text()); num = lambda k, v: d["facts"][k].index(v) if v in d["facts"][k] else 99
        rows = ",\n ".join("⟨%s, [%s], %d⟩" % (str(bool(x.get("floor"))).lower(), ", ".join(f"({K.index(k)}, {[num(k, v) for v in vs]})" for k, vs in x["when"].items()), lv(x["then"])) for x in d["rules"])
        pathlib.Path(f"{tmp}/c.txt").write_text("\n".join(" ".join(f"{K.index(k)} {num(k, v)}" for k, v in c["f"].items()) for c in C))
        pathlib.Path(f"{tmp}/Ask.lean").write_text(f"""import Rules
open Rules
def rows : List Rule := [{rows}]
def sizes : List Nat := {[len(v) for v in d["facts"].values()]}
def known (k : Nat) : List Nat := List.range (sizes.getD k 0)
def pairs : List Nat → List (Nat × Nat) | k :: v :: t => (k, v) :: pairs t | _ => []
def asked (l : List (Nat × Nat)) : Facts := fun k => l.lookup k
def main : IO Unit := do
  let l ← IO.FS.lines "{tmp}/c.txt"
  let out := l.toList.map fun t => let f := asked (pairs ((t.splitOn " ").filterMap String.toNat?)); [level known rows f, if discards known rows f then 1 else 0]
  IO.println s!"VECTORS {{out}}"
""")
        got = lean.printed("Rules", f"{tmp}/Ask.lean", "--run")
    floors = {x["id"] for x in d["rules"] if x.get("floor")}
    diff = [c for c, (l, _) in zip(C, got) if c["level"] != l] + [c for c, (_, k) in zip(C, got) if c["discard"] and not k]
    return (f"rules: {n} promises proved, {len(floors)} floors. {r.stdout.strip()}, {len(C)} agree with Lean" if not diff else f"rules: {len(diff)} answers differ from Lean, first {diff[0]}"), bool(diff)
def planted():
    """Make a clean copy pass before checking one fault at a time."""
    faults = json.loads((here / "planted.json").read_text())["faults"]

    def check(folder):
        for args in ((here / "rules-check.mjs", folder), (folder / "tools-check.mjs",)):
            result = node(*args)
            if result.returncode:
                return result
        return None

    def one(fault, base):
        with tempfile.TemporaryDirectory() as tmp:
            folder = pathlib.Path(tmp)
            shutil.copytree(base, folder, dirs_exist_ok=True)
            target = folder / fault["file"]
            source = target.read_text()
            if "tool" in fault:
                data = json.loads(source)
                item = next(m for m in data["manifests"] if m["id"] == fault["tool"])
                if "setting" in fault:
                    item = next(s for s in item["settings"] if s["id"] == fault["setting"])
                old = item.pop(fault["field"])
                if "value" in fault:
                    if old == fault["value"]:
                        return fault["name"] + " (no change)"
                    item[fault["field"]] = fault["value"]
                target.write_text(json.dumps(data))
            else:
                if fault["find"] not in source:
                    return fault["name"] + " (nothing to break)"
                target.write_text(source.replace(fault["find"], fault["put"], 1))
            error = check(folder)
            if error is None:
                return fault["name"]
            if "SyntaxError:" in error.stderr or "ERR_MODULE_NOT_FOUND" in error.stderr:
                return fault["name"] + " (checker failed to load)"

    with tempfile.TemporaryDirectory() as tmp:
        base = pathlib.Path(tmp)
        for name in ("rules.mjs", "rules-cases.json", "catalog.mjs", "differences.json",
                     "differences.mjs", "tools-check.mjs"):
            shutil.copy(here / name, base)
        shutil.copy(rules_file, base)
        shutil.copy(manifest_file, base)
        error = check(base)
        if error:
            return "clean copy rejected: " + error.stderr, True
        with ThreadPoolExecutor(4) as pool:
            missed = [x for x in pool.map(lambda fault: one(fault, base), faults) if x]
    if missed:
        return "planted, not caught: " + "; ".join(missed), True
    return f"planted: all {len(faults)} faults caught", False


def tools(): r = node(here / "tools-check.mjs"); return f"tools: {r.stdout.strip()}{r.stderr}", r.returncode
if __name__ == "__main__":
    with ThreadPoolExecutor(4) as ex: res = [f.result() for f in [ex.submit(x) for x in (steps, rules, tools, planted)]]
    print("\n".join(m for m, _ in res)); sys.exit(any(c for _, c in res))
