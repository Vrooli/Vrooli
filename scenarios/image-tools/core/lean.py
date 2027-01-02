"""Prove a Lean file and run another against it, with the repository's own runner."""
import importlib.util, json, os, pathlib, re, subprocess, tempfile
here = pathlib.Path(__file__).resolve().parent; repo = next(p for p in here.parents if (p / "tools/lean-runner").is_dir())
spec = importlib.util.spec_from_file_location("lean_runner", repo / "tools/lean-runner/lean_runner.py"); runner = importlib.util.module_from_spec(spec); spec.loader.exec_module(runner)
def prove(name):
    """Every theorem is checked, and none may lean on an unproved step."""
    model = here / f"{name}.lean"; names = re.findall(r"^theorem\s+(\w+)", model.read_text(), re.M)
    out = runner.run(("import " + name + "\n" + "\n".join(f"#print axioms {name}.{n}" for n in names) + "\n").encode(), len(names), refused=f"Lean refused {name}.lean", timeout=100, imports=[model])
    return len(names), out[0]
def printed(name, script, *more):
    """What `script` prints after the word VECTORS."""
    with tempfile.TemporaryDirectory() as tmp:
        lean = str(runner.toolchain()); env = {**os.environ, "LEAN_PATH": tmp}
        subprocess.run([lean, "-o", f"{tmp}/{name}.olean", str(here / f"{name}.lean")], check=True, env=env, timeout=100, cwd=here)      # Lean refuses a file outside the folder it runs in
        r = subprocess.run([lean, *more, str(script)], env=env, cwd=pathlib.Path(script).parent, timeout=100, capture_output=True, text=True)
        if r.returncode or "VECTORS " not in r.stdout: raise SystemExit(f"Lean could not run {pathlib.Path(script).name}:\n{(r.stdout + r.stderr)[:1500]}")
        return json.loads(r.stdout.split("VECTORS ", 1)[1])
